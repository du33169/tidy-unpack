package archive

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBaseName(t *testing.T) {
	cases := map[string]string{
		"x.zip":         "x",
		"x.tar.gz":      "x",
		"x.TGZ":         "x",
		"x.part01.rar":  "x",
		"x.part1.rar":   "x",
		"x.7z.001":      "x",
		"x.y.zip":       "x.y",
		"x":             "x",
		"my file.7z":    "my file",
		"data.tar.zst":  "data",
		"photos.tar":    "photos",
		"setup.exe.zip": "setup.exe",
	}
	for in, want := range cases {
		if got := BaseName(in); got != want {
			t.Errorf("BaseName(%q) = %q, want %q", in, got, want)
		}
	}
}

func touch(t *testing.T, dir string, names ...string) {
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolveVolumes(t *testing.T) {
	d := t.TempDir()
	touch(t, d, "a.7z.001", "a.7z.002", "a.7z.003",
		"b.part1.rar", "b.part2.rar",
		"c.rar", "c.r00", "c.r01",
		"e.zip", "e.z01",
		"single.zip")
	sets := Resolve([]string{
		filepath.Join(d, "a.7z.002"), filepath.Join(d, "a.7z.001"), // dedupe
		filepath.Join(d, "b.part2.rar"),
		filepath.Join(d, "c.r01"),
		filepath.Join(d, "e.z01"),
		filepath.Join(d, "single.zip"),
	})
	if len(sets) != 5 {
		t.Fatalf("got %d sets: %+v", len(sets), sets)
	}
	check := func(i int, first string, vols int) {
		t.Helper()
		if filepath.Base(sets[i].First) != first || len(sets[i].Volumes) != vols {
			t.Errorf("set %d = %s (%d vols), want %s (%d)", i, filepath.Base(sets[i].First), len(sets[i].Volumes), first, vols)
		}
	}
	check(0, "a.7z.001", 3)
	check(1, "b.part1.rar", 2)
	check(2, "c.rar", 3)
	check(3, "e.zip", 2)
	check(4, "single.zip", 1)
}

func TestIsArchive(t *testing.T) {
	for in, want := range map[string]bool{"x.tar.gz": true, "x.TGZ": true, "x.zip": true, "x.tar": true, "x.7z": true, "x.txt": false, "x": false} {
		if IsArchive(in) != want {
			t.Errorf("IsArchive(%q) != %v", in, want)
		}
	}
}
