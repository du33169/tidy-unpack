//go:build windows

package sevenzip

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"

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

// Detect looks for 7z.exe: PATH first, then the registry, then the default
// install locations on C:.
func Detect() (Detection, bool) {
	for _, name := range []string{"7z.exe", "7za.exe", "7zz.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			return Detection{p, "PATH"}, true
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
				if isFile(p) {
					k.Close()
					return Detection{p, i18n.M("registry")}, true
				}
			}
		}
		k.Close()
	}

	for _, p := range []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	} {
		if isFile(p) {
			return Detection{p, i18n.M("default install location")}, true
		}
	}
	return Detection{}, false
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
