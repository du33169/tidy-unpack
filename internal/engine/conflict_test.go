package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/sevenzip"
)

// stubRecycle makes recycle delete for real (keeping the Recycle Bin clean)
// and records what it was given.
func stubRecycle(t *testing.T) *[]string {
	t.Helper()
	var got []string
	old := recycle
	recycle = func(paths ...string) error {
		for _, p := range paths {
			got = append(got, p)
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		}
		return nil
	}
	t.Cleanup(func() { recycle = old })
	return &got
}

// writeFiles creates files with the given contents (relative slash paths).
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for n, c := range files {
		p := filepath.Join(root, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// packFiles creates the archive arc holding files.
func packFiles(t *testing.T, exe, arc string, files map[string]string) {
	t.Helper()
	src := t.TempDir()
	writeFiles(t, src, files)
	if err := os.MkdirAll(filepath.Dir(arc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := addArchive(exe, arc, src); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

// conflictPrompt answers conflict questions and records them: ordinary ones
// with mode (and "apply to all" = all), those about the archive itself with
// answer.
type conflictPrompt struct {
	noPrompt
	mode   config.Conflict
	all    bool
	answer config.Conflict
	asked  *[]ConflictRequest // ordinary questions
	source *[]ConflictRequest // questions about the archive
}

func (p conflictPrompt) Conflict(req ConflictRequest) (config.Conflict, bool, bool) {
	if req.Source != "" {
		*p.source = append(*p.source, req)
		return p.answer, true, true // "apply to all" must not stick for the archive
	}
	*p.asked = append(*p.asked, req)
	return p.mode, p.all, true
}

// Placing a result over the archive being extracted (or over a folder that
// holds it) must ask, even after "apply to all", and deleting the original
// afterwards must not remove the extracted content.
func TestSourceConflict(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	cases := []struct {
		name     string
		mode     config.Conflict   // answer to ordinary conflicts, for all of them
		answer   config.Conflict   // the user's answer for the source
		source   string            // the archive, relative to dest
		content  map[string]string // its content
		rule     config.Rule
		want     []string          // tree of dest afterwards
		contents map[string]string // some file contents afterwards
		deleted  bool              // Result.Deleted
	}{
		{name: "overwrite-answer-rename", mode: config.ConflictOverwrite, answer: config.ConflictRename,
			source: "pkg.zip", content: map[string]string{"pkg.zip": "inner"}, rule: config.RulePerType,
			want: []string{"pkg (1).zip"}, contents: map[string]string{"pkg (1).zip": "inner"}, deleted: true},
		{name: "replace-answer-rename", mode: config.ConflictReplace, answer: config.ConflictRename,
			source: "pkg.zip", content: map[string]string{"pkg.zip": "inner"}, rule: config.RulePerType,
			want: []string{"pkg (1).zip"}, contents: map[string]string{"pkg (1).zip": "inner"}, deleted: true},
		{name: "answer-replace", mode: config.ConflictOverwrite, answer: config.ConflictReplace,
			source: "pkg.zip", content: map[string]string{"pkg.zip": "inner"}, rule: config.RulePerType,
			want: []string{"pkg.zip"}, contents: map[string]string{"pkg.zip": "inner"}, deleted: true},
		// skipping the new item keeps the archive, so it is not deleted either
		{name: "answer-skip", mode: config.ConflictOverwrite, answer: config.ConflictSkip,
			source: "pkg.zip", content: map[string]string{"pkg.zip": "inner"}, rule: config.RulePerType,
			want: []string{"pkg.zip"}, deleted: false},
		// the archive sits deeper in a folder that is merged
		{name: "merge-into-folder", mode: config.ConflictOverwrite, answer: config.ConflictRename,
			source: "sub/pkg.zip", content: map[string]string{"sub/pkg.zip": "inner", "sub/b.txt": "b"}, rule: config.RuleHere,
			want:     []string{"sub/", "sub/b.txt", "sub/pkg (1).zip"},
			contents: map[string]string{"sub/pkg (1).zip": "inner"}, deleted: true},
		// a file would replace the folder that holds the archive
		{name: "file-over-folder", mode: config.ConflictOverwrite, answer: config.ConflictRename,
			source: "sub/pkg.zip", content: map[string]string{"sub": "file"}, rule: config.RulePerType,
			want: []string{"sub (1)", "sub/"}, contents: map[string]string{"sub (1)": "file"}, deleted: true},
		{name: "replace-folder", mode: config.ConflictReplace, answer: config.ConflictRename,
			source: "sub/pkg.zip", content: map[string]string{"sub": "file"}, rule: config.RulePerType,
			want: []string{"sub (1)", "sub/"}, contents: map[string]string{"sub (1)": "file"}, deleted: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stubRecycle(t)
			out := t.TempDir()
			arc := filepath.Join(out, filepath.FromSlash(c.source))
			packFiles(t, det.Path, arc, c.content)
			orig := readFile(t, arc)

			cfg := config.Default()
			cfg.Integration.SevenZipPath = det.Path
			cfg.Behavior.DeleteArchiveAfterExtract = true
			cfg.Behavior.ExtractNestedArchives = false
			cfg.Rule.PerType.SingleFile = config.ActHere
			var ordinary, asked []ConflictRequest
			r := NewRunner(Options{Config: cfg, Rule: c.rule, DestDir: out,
				Prompter: conflictPrompt{mode: c.mode, all: true, answer: c.answer, asked: &ordinary, source: &asked}})
			res, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := listTree(t, out); !reflect.DeepEqual(got, c.want) {
				t.Errorf("tree %v, want %v", got, c.want)
			}
			for n, want := range c.contents {
				if got := readFile(t, filepath.Join(out, filepath.FromSlash(n))); got != want {
					t.Errorf("%s = %q, want %q", n, got, want)
				}
			}
			if !c.deleted && readFile(t, arc) != orig {
				t.Errorf("the archive was changed")
			}
			if res.Deleted != c.deleted {
				t.Errorf("Deleted = %v, want %v", res.Deleted, c.deleted)
			}
			if len(asked) != 1 || asked[0].Source != arc {
				t.Errorf("asked %v, want once about the source %s", asked, arc)
			}
			if c.answer == config.ConflictRename && len(asked) == 1 {
				for n := range c.contents { // the renamed item
					if want := filepath.Join(out, filepath.FromSlash(n)); asked[0].RenameTo != want {
						t.Errorf("RenameTo = %q, want %q", asked[0].RenameTo, want)
					}
				}
			}
			if r.sticky != "" && r.sticky != c.mode {
				t.Errorf("the answer about the source stuck: %q", r.sticky)
			}
		})
	}
}

// Another run's file at the same path is not the archive that was recorded:
// unchanged must tell them apart, also on Windows where os.Stat reads the
// file ID lazily.
func TestUnchanged(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.zip")
	writeFiles(t, d, map[string]string{"a.zip": "one"})
	id, err := fileID(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := unchanged(p, id); err != nil {
		t.Fatalf("same file: %v", err)
	}
	// replaced like place does: the old one removed, a new one moved in
	other := filepath.Join(d, "b")
	writeFiles(t, d, map[string]string{"b": "two"})
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, p); err != nil {
		t.Fatal(err)
	}
	if err := unchanged(p, id); err == nil {
		t.Error("replaced file reported unchanged")
	}
	if err := unchanged(p, nil); err == nil {
		t.Error("unknown identity reported unchanged")
	}
	os.Remove(p)
	if err := unchanged(p, id); !os.IsNotExist(err) {
		t.Errorf("missing file: %v", err)
	}
}

func TestWithin(t *testing.T) {
	cases := []struct {
		p, dir string
		want   bool
	}{
		{`C:\a\b.zip`, `C:\a`, true},
		{`C:\A\B.zip`, `c:\a\b.zip`, true},
		{`C:\a\sub\b.zip`, `C:\A`, true},
		{`C:\ab\b.zip`, `C:\a`, false},
		{`C:\a`, `C:\a\b`, false},
		{`C:\b.zip`, `C:\`, true},
	}
	for _, c := range cases {
		if got := within(c.p, c.dir); got != c.want {
			t.Errorf("within(%q, %q) = %v, want %v", c.p, c.dir, got, c.want)
		}
	}
}

// Only what this run placed counts as output: an existing archive kept by
// "skip" must not be extracted next.
func TestSkippedOutputNotNext(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	cases := []struct {
		mode    config.Conflict
		next    string // Result.Next relative to dest, "" = none
		outputs int
		content string // inner.zip afterwards
	}{
		{config.ConflictSkip, "", 0, "old"},
		{config.ConflictOverwrite, "inner.zip", 1, "new"},
		{config.ConflictRename, "inner (1).zip", 1, "old"},
	}
	for _, c := range cases {
		t.Run(string(c.mode), func(t *testing.T) {
			stubRecycle(t)
			out := t.TempDir()
			writeFiles(t, out, map[string]string{"inner.zip": "old"})
			outer := filepath.Join(out, "outer.7z")
			packFiles(t, det.Path, outer, map[string]string{"inner.zip": "new"})

			cfg := config.Default()
			cfg.Integration.SevenZipPath = det.Path
			cfg.Behavior.ExtractNestedArchives = true
			cfg.Rule.PerType.SingleFile = config.ActHere
			var asked []ConflictRequest
			r := NewRunner(Options{Config: cfg, Rule: config.RulePerType,
				Prompter: conflictPrompt{mode: c.mode, asked: &asked}})
			res, err := r.Run(context.Background(), archive.Resolve([]string{outer})[0], nil)
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if c.next != "" {
				want = filepath.Join(out, c.next)
			}
			if res.Next != want {
				t.Errorf("Next = %q, want %q", res.Next, want)
			}
			if len(res.Outputs) != c.outputs {
				t.Errorf("Outputs = %v, want %d", res.Outputs, c.outputs)
			}
			if got := readFile(t, filepath.Join(out, "inner.zip")); got != c.content {
				t.Errorf("inner.zip = %q, want %q", got, c.content)
			}
		})
	}
}

// Every conflict is asked, until the user answers with "apply to all": the
// rest of the batch (the same Runner) then follows that answer.
func TestConflictAlwaysAsked(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	for _, all := range []bool{false, true} {
		stubRecycle(t)
		out := t.TempDir()
		writeFiles(t, out, map[string]string{"a.txt": "old", "b.txt": "old", "c.txt": "old"})
		arc1 := filepath.Join(t.TempDir(), "one.7z")
		packFiles(t, det.Path, arc1, map[string]string{"a.txt": "new", "b.txt": "new"})
		arc2 := filepath.Join(t.TempDir(), "two.7z")
		packFiles(t, det.Path, arc2, map[string]string{"c.txt": "new"})

		cfg := config.Default()
		cfg.Integration.SevenZipPath = det.Path
		var asked []ConflictRequest
		r := NewRunner(Options{Config: cfg, Rule: config.RuleHere, DestDir: out,
			Prompter: conflictPrompt{mode: config.ConflictSkip, all: all, asked: &asked}})
		for _, arc := range []string{arc1, arc2} {
			if _, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil); err != nil {
				t.Fatal(err)
			}
		}
		want := 3
		if all {
			want = 1
		}
		if len(asked) != want {
			t.Errorf("all=%v: asked %d times, want %d", all, len(asked), want)
		}
		for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
			if got := readFile(t, filepath.Join(out, n)); got != "old" {
				t.Errorf("all=%v: %s = %q, want the kept old one", all, n, got)
			}
		}
	}
}

// cancelPrompt cancels the run when asked about a conflict, then answers
// with mode, like closing the window while placing.
type cancelPrompt struct {
	noPrompt
	cancel context.CancelFunc
	mode   config.Conflict
}

func (p cancelPrompt) Conflict(ConflictRequest) (config.Conflict, bool, bool) {
	p.cancel()
	return p.mode, false, true
}

// Canceled while results are placed: placing is finished, but the original
// archive is not deleted and the run reports the cancel.
func TestCanceledWhilePlacingKeepsArchive(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	recycled := stubRecycle(t)
	out := t.TempDir()
	writeFiles(t, out, map[string]string{"a.txt": "old"})
	arc := filepath.Join(out, "arc.7z")
	packFiles(t, det.Path, arc, map[string]string{"a.txt": "new"})

	cfg := config.Default()
	cfg.Integration.SevenZipPath = det.Path
	cfg.Behavior.DeleteArchiveAfterExtract = true
	cfg.Behavior.ExtractNestedArchives = true
	cfg.Rule.PerType.SingleFile = config.ActHere
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := NewRunner(Options{Config: cfg, Rule: config.RulePerType,
		Prompter: cancelPrompt{cancel: cancel, mode: config.ConflictOverwrite}})
	res, err := r.Run(ctx, archive.Resolve([]string{arc})[0], nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res.Deleted || len(*recycled) > 0 {
		t.Errorf("deleted after cancel: Deleted=%v, recycled %v", res.Deleted, *recycled)
	}
	if res.Next != "" {
		t.Errorf("Next = %q after cancel", res.Next)
	}
	if got := readFile(t, filepath.Join(out, "a.txt")); got != "new" {
		t.Errorf("a.txt = %q, want the placed new one", got)
	}
	if got := listTree(t, out); !reflect.DeepEqual(got, []string{"a.txt", "arc.7z"}) {
		t.Errorf("left: %v", got)
	}
}
