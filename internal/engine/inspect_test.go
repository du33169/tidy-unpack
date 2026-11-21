package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/sevenzip"
)

func flatten(n *Node, prefix string, out *[]string) {
	for _, c := range n.Children {
		p := prefix + c.Name
		if c.Dir {
			*out = append(*out, p+"/")
			flatten(c, p+"/", out)
		} else {
			*out = append(*out, p)
		}
	}
}

// The preview (7z listing) must classify content exactly like the analysis
// of the extracted files, otherwise the chosen layout would not apply.
func TestInspectMatchesExtraction(t *testing.T) {
	det, ok := sevenzip.Detect()
	if !ok {
		t.Skip("7-Zip not installed")
	}
	cases := []struct {
		name, ext string
		files     []string
		shape     config.Shape
	}{
		{"nested", ".7z", []string{"A/B/x.txt", "A/B/y/z.txt"}, config.ShapeNested},
		{"single-dir", ".zip", []string{"A/x.txt", "A/y.txt"}, config.ShapeSingleDir},
		{"single-file", ".zip", []string{"f.txt"}, config.ShapeSingleFile},
		{"multi", ".7z", []string{"a.txt", "D/b.txt"}, config.ShapeMultiple},
		{"targz", ".tar", []string{"P/Q/x.txt", "P/Q/w.txt"}, config.ShapeNested},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tmp := t.TempDir()
			src := filepath.Join(tmp, "src")
			mk(t, src, c.files...)
			arc := filepath.Join(tmp, "pkg"+c.ext)
			if err := addArchive(det.Path, arc, src); err != nil {
				t.Fatal(err)
			}
			if c.name == "targz" {
				gz := arc + ".gz"
				if err := run7z(det.Path, "a", "-tgzip", gz, arc); err != nil {
					t.Fatal(err)
				}
				os.Remove(arc)
				arc = gz
			}
			set := archive.Resolve([]string{arc})[0]
			got, err := Inspect(context.Background(), det.Path, set, "")
			if err != nil {
				t.Fatal(err)
			}
			if got.Shape != c.shape {
				t.Errorf("shape %v, want %v", got.Shape, c.shape)
			}
			var gotTree, wantTree []string
			flatten(got.Root, "", &gotTree)
			want, err := Analyze(src)
			if err != nil {
				t.Fatal(err)
			}
			flatten(want.Root, "", &wantTree)
			if !reflect.DeepEqual(gotTree, wantTree) || !reflect.DeepEqual(got.Chain, want.Chain) {
				t.Errorf("listing %v chain %v\nextracted %v chain %v", gotTree, got.Chain, wantTree, want.Chain)
			}
			if c.name == "targz" && !strings.HasSuffix(arc, ".tar.gz") {
				t.Fatal("bad fixture")
			}
		})
	}
}

func TestRunPlanAppliesPreviewChoice(t *testing.T) {
	det, ok := sevenzip.Detect()
	if !ok {
		t.Skip("7-Zip not installed")
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	mk(t, src, "A/B/x.txt", "A/B/y.txt")
	arc := filepath.Join(tmp, "pkg.7z")
	if err := addArchive(det.Path, arc, src); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "out")
	os.Mkdir(out, 0o755)
	set := archive.Resolve([]string{arc})[0]
	an, err := Inspect(context.Background(), det.Path, set, "")
	if err != nil {
		t.Fatal(err)
	}
	// archive-name folder + B, drop A
	keep := Keep{Archive: true, Levels: []bool{false, true}}
	cfg := config.Default()
	cfg.SevenZipPath = det.Path
	r := NewRunner(Options{Config: cfg, Policy: config.PolicyFlatten, DestDir: out, Prompter: noPrompt{}})
	if _, err := r.RunPlan(context.Background(), set, Plan{Keep: &keep, ChainLen: len(an.Chain)}, nil); err != nil {
		t.Fatal(err)
	}
	got := listTree(t, out)
	want := []string{"pkg/", "pkg/B/", "pkg/B/x.txt", "pkg/B/y.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
