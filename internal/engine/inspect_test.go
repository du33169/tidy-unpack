package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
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
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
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
			set := archive.Resolve([]string{arc})[0]
			got, _, err := Inspect(context.Background(), det.Path, set, "")
			if err != nil {
				t.Fatal(err)
			}
			if got.Shape != c.shape {
				t.Errorf("shape %v, want %v", got.Shape, c.shape)
			}
			var gotTree []string
			flatten(got.Root, "", &gotTree)
			sort.Strings(gotTree)
			wantTree := listTree(t, src)
			want, err := Analyze(src)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotTree, wantTree) || got.Shape != want.Shape || !reflect.DeepEqual(got.Chain, want.Chain) {
				t.Errorf("listing %v %v chain %v\nextracted %v %v chain %v", gotTree, got.Shape, got.Chain, wantTree, want.Shape, want.Chain)
			}
		})
	}
}

func TestRunPlanAppliesPreviewChoice(t *testing.T) {
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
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
	an, _, err := Inspect(context.Background(), det.Path, set, "")
	if err != nil {
		t.Fatal(err)
	}
	// archive-name folder + B, drop A
	keep := Keep{Archive: true, Levels: []bool{false, true}}
	cfg := config.Default()
	cfg.Integration.SevenZipPath = det.Path
	r := NewRunner(Options{Config: cfg, Rule: config.RuleHere, DestDir: out, Prompter: noPrompt{}})
	if _, err := r.RunPlan(context.Background(), set, Plan{Keep: &keep, ChainLen: len(an.Chain)}, nil); err != nil {
		t.Fatal(err)
	}
	got := listTree(t, out)
	want := []string{"pkg/", "pkg/B/", "pkg/B/x.txt", "pkg/B/y.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
