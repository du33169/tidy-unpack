package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/sevenzip"
)

// mk creates files; names ending in "/" are directories.
func mk(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(root, filepath.FromSlash(n))
		if strings.HasSuffix(n, "/") {
			os.MkdirAll(p, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnalyze(t *testing.T) {
	cases := []struct {
		files []string
		shape config.Shape
		chain []string
	}{
		{[]string{"f.txt"}, config.ShapeSingleFile, nil},
		{[]string{"A/x", "A/y"}, config.ShapeSingleDir, []string{"A"}},
		{[]string{"A/x"}, config.ShapeSingleDir, []string{"A"}},
		{[]string{"A/B/x", "A/B/y"}, config.ShapeNested, []string{"A", "B"}},
		{[]string{"A/B/C/x"}, config.ShapeNested, []string{"A", "B", "C"}},
		{[]string{"A/B/x", "A/y"}, config.ShapeSingleDir, []string{"A"}},
		{[]string{"a", "b"}, config.ShapeMultiple, nil},
	}
	for _, c := range cases {
		d := t.TempDir()
		mk(t, d, c.files...)
		a, err := Analyze(d)
		if err != nil {
			t.Fatal(err)
		}
		if a.Shape != c.shape || !reflect.DeepEqual(a.Chain, c.chain) {
			t.Errorf("%v: got %v %v, want %v %v", c.files, a.Shape, a.Chain, c.shape, c.chain)
		}
	}
}

// manyFiles returns n file names inside dir ("" = top level).
func manyFiles(dir string, n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("%sf%05d", dir, i)
	}
	return names
}

// A large first folder must not hide its siblings: the content is several
// entries, not a single folder whose wrapper could be dropped.
func TestAnalyzeLargeContent(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		shape config.Shape
		chain []string
	}{
		{"big folder and file", append(manyFiles("A/", maxNodes), "important.txt"), config.ShapeMultiple, nil},
		{"big folder and folder", append(manyFiles("A/", maxNodes), "B/x"), config.ShapeMultiple, nil},
		{"wrapped", append(manyFiles("A/B/", maxNodes), "A/y"), config.ShapeSingleDir, []string{"A"}},
		{"deep chain", manyFiles("A/B/C/", maxNodes+1), config.ShapeNested, []string{"A", "B", "C"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := t.TempDir()
			mk(t, d, c.files...)
			a, err := Analyze(d)
			if err != nil {
				t.Fatal(err)
			}
			if a.Shape != c.shape || !reflect.DeepEqual(a.Chain, c.chain) {
				t.Errorf("Analyze: got %v %v, want %v %v", a.Shape, a.Chain, c.shape, c.chain)
			}
			// the listing must agree, whatever the entry order
			slices.Reverse(c.files)
			var entries []sevenzip.Entry
			for _, f := range c.files {
				entries = append(entries, sevenzip.Entry{Path: f})
			}
			l, err := FromEntries(entries)
			if err != nil {
				t.Fatal(err)
			}
			if l.Shape != c.shape || !reflect.DeepEqual(l.Chain, c.chain) {
				t.Errorf("FromEntries: got %v %v, want %v %v", l.Shape, l.Chain, c.shape, c.chain)
			}
		})
	}
}

func countNodes(n *Node) int {
	c := len(n.Children)
	for _, ch := range n.Children {
		c += countNodes(ch)
	}
	return c
}

// The preview tree is cut level by level, keeping the chain and the
// payload's entries in full.
func TestFromEntriesPrune(t *testing.T) {
	var entries []sevenzip.Entry
	for _, f := range manyFiles("A/D/", maxNodes) {
		entries = append(entries, sevenzip.Entry{Path: f})
	}
	for _, f := range manyFiles("A/", maxNodes+10) {
		entries = append(entries, sevenzip.Entry{Path: f})
	}
	a, err := FromEntries(entries)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Chain, []string{"A"}) {
		t.Fatalf("chain %v", a.Chain)
	}
	p := Payload(a)
	if len(p.Children) != maxNodes+11 || p.Truncated {
		t.Errorf("payload has %d entries (truncated %v), want all %d", len(p.Children), p.Truncated, maxNodes+11)
	}
	d := p.Children[0]
	if d.Name != "D" || len(d.Children) != 0 || !d.Truncated {
		t.Errorf("deep folder %s: %d entries, truncated %v", d.Name, len(d.Children), d.Truncated)
	}

	// shallow entries first; folders that lose entries are marked
	entries = nil
	for _, f := range append(manyFiles("A/", maxNodes), "B/x", "c.txt") {
		entries = append(entries, sevenzip.Entry{Path: f})
	}
	a, err = FromEntries(entries)
	if err != nil {
		t.Fatal(err)
	}
	var top []string
	for _, c := range a.Root.Children {
		top = append(top, c.Name)
	}
	if !reflect.DeepEqual(top, []string{"A", "B", "c.txt"}) || a.Root.Truncated {
		t.Errorf("top level %v (truncated %v)", top, a.Root.Truncated)
	}
	if n := countNodes(a.Root); n > maxNodes {
		t.Errorf("%d nodes kept, want at most %d", n, maxNodes)
	}
	if !a.Root.Children[0].Truncated {
		t.Errorf("A not marked truncated")
	}
}

func TestRemoveChain(t *testing.T) {
	d := t.TempDir()
	mk(t, d, "A/B/")
	if err := removeChain(d, []string{"A", "B"}); err != nil {
		t.Fatal(err)
	}
	if got := listTree(t, d); len(got) != 0 {
		t.Errorf("left %v", got)
	}

	d = t.TempDir()
	mk(t, d, "A/", "important.txt")
	if err := removeChain(d, []string{"A"}); err == nil {
		t.Error("content left behind was not reported")
	}
	if got := listTree(t, d); !reflect.DeepEqual(got, []string{"important.txt"}) {
		t.Errorf("left %v", got)
	}
}

func TestComponents(t *testing.T) {
	chain := []string{"A", "B", "C"}
	cases := map[config.Action]string{
		config.ActParent:     "x/A/B/C",
		config.ActHere:       "A/B/C",
		config.ActNoFolders:  "",
		config.ActParentOnly: "x",
		config.ActTopOnly:    "A",
	}
	for act, want := range cases {
		got := strings.Join(KeepFor(act, len(chain)).Components("x", chain), "/")
		if got != want {
			t.Errorf("%s: got %q want %q", act, got, want)
		}
	}
}

func listTree(t *testing.T, root string) []string {
	var out []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if p == root || err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			rel += "/"
		}
		out = append(out, rel)
		return nil
	})
	sort.Strings(out)
	return out
}

type noPrompt struct{}

func (noPrompt) ChooseLayout(LayoutRequest) (Keep, bool, bool)          { return Keep{}, false, false }
func (noPrompt) Password(PasswordRequest) (string, bool, bool)          { return "", false, false }
func (noPrompt) Conflict(ConflictRequest) (config.Conflict, bool, bool) { return "", false, false }

// initialPrompt accepts the suggested layout, as the preview does.
type initialPrompt struct{ noPrompt }

func (initialPrompt) ChooseLayout(req LayoutRequest) (Keep, bool, bool) {
	return req.Initial, req.DeleteOriginal, true
}

// End-to-end with a real 7-Zip (skipped when not installed).
func TestRunEndToEnd(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	type tc struct {
		name  string
		files []string
		rule  config.Rule
		want  []string
	}
	cases := []tc{
		{"nested-default", []string{"A/B/x.txt", "A/B/y/z.txt"}, config.RuleDefault,
			[]string{"A/", "A/B/", "A/B/x.txt", "A/B/y/", "A/B/y/z.txt"}},
		{"single-dir-default", []string{"A/x.txt", "A/y.txt"}, config.RuleDefault,
			[]string{"A/", "A/x.txt", "A/y.txt"}},
		{"single-file-default", []string{"f.txt"}, config.RuleDefault, []string{"f.txt"}},
		{"multi-default", []string{"a.txt", "b.txt"}, config.RuleDefault,
			[]string{"pkg/", "pkg/a.txt", "pkg/b.txt"}},
		{"nested-keep", []string{"A/B/x.txt"}, config.RuleParent,
			[]string{"pkg/", "pkg/A/", "pkg/A/B/", "pkg/A/B/x.txt"}},
		{"nested-extract-here", []string{"A/B/x.txt", "A/B/w.txt"}, config.RuleHere,
			[]string{"A/", "A/B/", "A/B/w.txt", "A/B/x.txt"}},
		{"single-dir-extract-here", []string{"A/x.txt"}, config.RuleHere,
			[]string{"A/", "A/x.txt"}},
		{"multi-extract-here", []string{"a.txt", "b.txt"}, config.RuleHere,
			[]string{"a.txt", "b.txt"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := t.TempDir()
			mk(t, src, c.files...)
			out := t.TempDir()
			arc := filepath.Join(out, "pkg.7z")
			if err := addArchive(det.Path, arc, src); err != nil {
				t.Fatal(err)
			}
			cfg := config.Default()
			cfg.Integration.SevenZipPath = det.Path
			r := NewRunner(Options{Config: cfg, Rule: c.rule, Prompter: initialPrompt{}})
			if _, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil); err != nil {
				t.Fatal(err)
			}
			os.Remove(arc)
			if got := listTree(t, out); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v\nwant %v", got, c.want)
			}
		})
	}

	// tar.gz double layer (two runs, following Result.Next like the task
	// queue does) + conflict rename
	t.Run("targz-and-rename", func(t *testing.T) {
		src := t.TempDir()
		mk(t, src, "A/x.txt", "A/y.txt")
		out := t.TempDir()
		tar := filepath.Join(t.TempDir(), "pkg.tar")
		if err := addArchive(det.Path, tar, src); err != nil {
			t.Fatal(err)
		}
		gz := filepath.Join(out, "pkg.tar.gz")
		if err := run7z(det.Path, "a", "-tgzip", gz, tar); err != nil {
			t.Fatal(err)
		}
		mk(t, out, "A/old.txt") // pre-existing target
		cfg := config.Default()
		cfg.Integration.SevenZipPath = det.Path
		cfg.Behavior.DeleteArchiveAfterExtract = false
		var asked []ConflictRequest
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault,
			Prompter: conflictPrompt{mode: config.ConflictRename, asked: &asked}})
		res, err := r.Run(context.Background(), archive.Resolve([]string{gz})[0], nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(out, "pkg.tar"); res.Next != want {
			t.Fatalf("Next = %q, want %q", res.Next, want)
		}
		next, err := r.Run(context.Background(), archive.Resolve([]string{res.Next})[0], nil)
		if err != nil {
			t.Fatal(err)
		}
		if next.Next != "" {
			t.Errorf("second run: Next = %q", next.Next)
		}
		os.Remove(gz)
		os.Remove(res.Next)
		want := []string{"A (1)/", "A (1)/x.txt", "A (1)/y.txt", "A/", "A/old.txt"}
		if got := listTree(t, out); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v\nwant %v", got, want)
		}
	})
}

type pwPrompt struct {
	noPrompt
	asked *int
}

func (p pwPrompt) Password(PasswordRequest) (string, bool, bool) {
	*p.asked++
	if *p.asked == 1 {
		return "wrong", false, true
	}
	return "secret", false, true
}

func TestPasswordRetry(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	for _, ext := range []string{".7z", ".zip"} {
		src := t.TempDir()
		mk(t, src, "A/x.txt")
		out := t.TempDir()
		arc := filepath.Join(out, "enc"+ext)
		args := []string{"a", "-psecret", arc, filepath.Join(src, "*")}
		if ext == ".7z" {
			args = append(args, "-mhe=on")
		}
		if err := run7z(det.Path, args...); err != nil {
			t.Fatal(err)
		}
		cfg := config.Default()
		cfg.Integration.SevenZipPath = det.Path
		asked := 0
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: pwPrompt{asked: &asked}})
		if _, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil); err != nil {
			t.Fatalf("%s: %v", ext, err)
		}
		os.Remove(arc)
		if asked != 2 {
			t.Errorf("%s: asked %d times, want 2", ext, asked)
		}
		if got := listTree(t, out); !reflect.DeepEqual(got, []string{"A/", "A/x.txt"}) {
			t.Errorf("%s: got %v", ext, got)
		}
	}
}

// Continuous extraction is not done by a run: a single archive placed
// directly in the destination is reported in Result.Next for a new run.
func TestResultNext(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	cases := []struct {
		name   string
		inner  string // the only file in the outer zip
		auto   bool
		single config.Action
		want   bool
	}{
		{"7z", "inner.7z", true, config.ActHere, true},
		{"tar", "inner.tar", true, config.ActHere, true},
		{"off", "inner.7z", false, config.ActHere, false},
		{"iso", "disk.iso", true, config.ActHere, false},
		{"in-folder", "inner.7z", true, config.ActParent, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tmp := t.TempDir()
			inner := filepath.Join(tmp, c.inner)
			if err := os.WriteFile(inner, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			out := t.TempDir()
			outer := filepath.Join(out, "outer.zip")
			if err := run7z(det.Path, "a", outer, inner); err != nil {
				t.Fatal(err)
			}
			cfg := config.Default()
			cfg.Integration.SevenZipPath = det.Path
			cfg.Behavior.ExtractNestedArchives = c.auto
			cfg.Rule.PerType.SingleFile = c.single
			r := NewRunner(Options{Config: cfg, Rule: config.RulePerType, Prompter: noPrompt{}})
			res, err := r.Run(context.Background(), archive.Resolve([]string{outer})[0], nil)
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if c.want {
				want = filepath.Join(out, c.inner)
			}
			if res.Next != want {
				t.Errorf("Next = %q, want %q (outputs %v)", res.Next, want, res.Outputs)
			}
		})
	}
}

// The preview's checkbox (Plan.Continue) overrides Config.Behavior.ExtractNestedArchives.
func TestPlanContinueOverrides(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	for _, c := range []struct{ auto, cont bool }{{true, false}, {false, true}} {
		inner := filepath.Join(t.TempDir(), "inner.7z")
		if err := os.WriteFile(inner, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		outer := filepath.Join(out, "outer.zip")
		if err := run7z(det.Path, "a", outer, inner); err != nil {
			t.Fatal(err)
		}
		cfg := config.Default()
		cfg.Integration.SevenZipPath = det.Path
		cfg.Behavior.ExtractNestedArchives = c.auto
		cfg.Rule.PerType.SingleFile = config.ActHere
		r := NewRunner(Options{Config: cfg, Rule: config.RulePerType, Prompter: noPrompt{}})
		cont := c.cont
		res, err := r.RunPlan(context.Background(), archive.Resolve([]string{outer})[0], Plan{Continue: &cont}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Next != ""; got != c.cont {
			t.Errorf("auto=%v cont=%v: Next = %q", c.auto, c.cont, res.Next)
		}
	}
}
