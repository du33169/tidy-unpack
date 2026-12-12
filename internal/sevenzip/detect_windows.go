//go:build windows

package sevenzip

import (
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tidyunpack/internal/fsutil"
	"tidyunpack/internal/i18n"
)

const createNoWindow = 0x08000000

func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// Detection is the result of Detect.
type Detection struct {
	Path   string
	Source string // i18n-marked English: "PATH", "registry", "default location"
}

// Detect lists the 7z executables found, best first: PATH, then the
// registry, then the default install locations. It only checks that the
// files exist (Find also checks that they run).
func Detect() []Detection {
	var found []Detection
	add := func(p, source string) {
		for _, d := range found {
			if strings.EqualFold(d.Path, p) {
				return
			}
		}
		found = append(found, Detection{p, source})
	}
	for _, name := range []string{"7z.exe", "7za.exe", "7zz.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			add(p, "PATH")
		}
	}

	type regLoc struct {
		root  registry.Key
		path  string
		flags uint32
	}
	locs := []regLoc{
		{registry.LOCAL_MACHINE, `SOFTWARE\7-Zip`, registry.WOW64_64KEY},
		{registry.LOCAL_MACHINE, `SOFTWARE\7-Zip`, registry.WOW64_32KEY},
		{registry.CURRENT_USER, `SOFTWARE\7-Zip`, 0},
	}
	for _, l := range locs {
		k, err := registry.OpenKey(l.root, l.path, registry.QUERY_VALUE|l.flags)
		if err != nil {
			continue
		}
		for _, v := range []string{"Path64", "Path"} {
			if dir, _, err := k.GetStringValue(v); err == nil && dir != "" {
				p := filepath.Join(dir, "7z.exe")
				if fsutil.IsFile(p) {
					add(p, i18n.M("registry"))
				}
			}
		}
		k.Close()
	}

	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		dir, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			continue
		}
		if p := filepath.Join(dir, "7-Zip", "7z.exe"); fsutil.IsFile(p) {
			add(p, i18n.M("default install location"))
		}
	}
	for _, d := range found {
		slog.Debug("7z candidate", "path", d.Path, "source", d.Source)
	}
	return found
}
