package engine

import (
	"fmt"
	"os/exec"
	"path/filepath"
)

// addArchive packs the contents of dir into arc (format from extension).
func addArchive(exe, arc, dir string) error {
	return run7z(exe, "a", arc, filepath.Join(dir, "*"))
}

func run7z(exe string, args ...string) error {
	out, err := exec.Command(exe, append(args, "-y", "-bso0")...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}
