package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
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

func (noPrompt) ChooseLayout(LayoutRequest) (Keep, bool, bool) { return Keep{}, false, false }
func (noPrompt) Password(string, bool) (string, bool)          { return "", false }
func (noPrompt) Conflict(string) (config.Conflict, bool, bool) { return "", false, false }

// End-to-end with a real 7-Zip (skipped when not installed).
func TestRunEndToEnd(t *testing.T) {
	det, ok := sevenzip.Detect()
	if !ok {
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
			[]string{"A/", "A/x.txt", "A/y/", "A/y/z.txt"}},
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
			cfg.SevenZipPath = det.Path
			r := NewRunner(Options{Config: cfg, Rule: c.rule, Prompter: noPrompt{}})
			if _, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil); err != nil {
				t.Fatal(err)
			}
			os.Remove(arc)
			if got := listTree(t, out); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v\nwant %v", got, c.want)
			}
		})
	}

	// tar.gz double layer + conflict rename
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
		cfg.SevenZipPath = det.Path
		cfg.Conflict = config.ConflictRename
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: noPrompt{}})
		if _, err := r.Run(context.Background(), archive.Resolve([]string{gz})[0], nil); err != nil {
			t.Fatal(err)
		}
		os.Remove(gz)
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

func (p pwPrompt) Password(string, bool) (string, bool) {
	*p.asked++
	if *p.asked == 1 {
		return "wrong", true
	}
	return "secret", true
}

func TestPasswordRetry(t *testing.T) {
	det, ok := sevenzip.Detect()
	if !ok {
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
		cfg.SevenZipPath = det.Path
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
