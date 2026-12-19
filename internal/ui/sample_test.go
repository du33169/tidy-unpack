package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestReadSample(t *testing.T) {
	dir := t.TempDir()
	for i := range 5 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := func(string) bool { return true }
	skipF0 := func(name string) bool { return name != "f0" }
	for _, tc := range []struct {
		n        int
		keep     func(string) bool
		wantLen  int
		wantMore bool
	}{
		{3, all, 3, true},
		{4, skipF0, 4, false}, // f0 is skipped, not counted
		{5, all, 5, false},
		{10, all, 5, false},
		{4, all, 4, true},
	} {
		out, more, err := readSample(dir, tc.n, tc.keep)
		if err != nil || len(out) != tc.wantLen || more != tc.wantMore {
			t.Errorf("n=%d: got %d entries, more=%v, err=%v; want %d, more=%v", tc.n, len(out), more, err, tc.wantLen, tc.wantMore)
		}
	}
	if _, _, err := readSample(filepath.Join(dir, "missing"), 3, all); err == nil {
		t.Error("missing folder: no error")
	}
}
