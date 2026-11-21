// Package archive knows about archive file names: multi-volume sets,
// compound extensions (.tar.gz) and the "clean" base name of an archive.
package archive

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	reNumbered = regexp.MustCompile(`(?i)^(.+)\.(\d{3})$`)          // x.7z.001
	rePartRar  = regexp.MustCompile(`(?i)^(.+)\.part(\d+)\.rar$`)   // x.part1.rar
	reOldRar   = regexp.MustCompile(`(?i)^(.+)\.r(\d{2})$`)         // x.r00
	reZipSplit = regexp.MustCompile(`(?i)^(.+)\.z(\d{2})$`)         // x.z01
	reSplitAny = regexp.MustCompile(`(?i)\.(part\d+\.rar|\d{3}|r\d{2}|z\d{2})$`)
)

// compressed single-stream wrappers whose content is usually a .tar
var tarWrappers = []string{
	".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tar.lz", ".tar.lzma", ".tar.z",
	".tgz", ".tbz", ".tbz2", ".txz", ".tzst", ".tlz", ".taz",
}

var streamExts = map[string]bool{
	".gz": true, ".bz2": true, ".xz": true, ".zst": true, ".lz": true, ".lzma": true, ".z": true,
	".tgz": true, ".tbz": true, ".tbz2": true, ".txz": true, ".tzst": true, ".tlz": true, ".taz": true,
}

// Extensions offered in the Explorer context menu.
var MenuExtensions = []string{
	".7z", ".zip", ".rar", ".tar", ".gz", ".tgz", ".bz2", ".tbz", ".tbz2", ".xz", ".txz",
	".zst", ".tzst", ".lzma", ".lz", ".iso", ".cab", ".arj", ".lzh", ".wim", ".001",
}

// Set is one logical archive (possibly multi-volume).
type Set struct {
	First   string   // path passed to 7z
	Volumes []string // all files belonging to the archive (incl. First)
}

// IsStreamWrapper reports whether the archive is a single-stream compressor
// (gz/xz/...) that typically wraps a .tar.
func IsStreamWrapper(path string) bool {
	return streamExts[strings.ToLower(filepath.Ext(stripVolumeSuffix(filepath.Base(path))))]
}

func stripVolumeSuffix(name string) string {
	if m := reNumbered.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// BaseName returns the clean name used for the "archive-name" top folder:
// "x.tar.gz" -> "x", "x.part01.rar" -> "x", "x.7z.001" -> "x".
func BaseName(path string) string {
	name := filepath.Base(path)
	if m := rePartRar.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	name = stripVolumeSuffix(name)
	lower := strings.ToLower(name)
	for _, ext := range tarWrappers {
		if strings.HasSuffix(lower, ext) && len(name) > len(ext) {
			return name[:len(name)-len(ext)]
		}
	}
	if ext := filepath.Ext(name); ext != "" && len(ext) < len(name) {
		return name[:len(name)-len(ext)]
	}
	return name
}

// Resolve groups input paths into archive sets, mapping any volume of a
// multi-volume archive to its first volume and de-duplicating.
func Resolve(paths []string) []Set {
	var out []Set
	seen := map[string]bool{}
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		s := resolveOne(abs)
		key := strings.ToLower(s.First)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

func resolveOne(path string) Set {
	dir, name := filepath.Split(path)
	siblings := func(re *regexp.Regexp, base string) []string {
		entries, _ := os.ReadDir(dir)
		type vol struct {
			path string
			n    int
		}
		var vols []vol
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			m := re.FindStringSubmatch(e.Name())
			if m == nil || !strings.EqualFold(m[1], base) {
				continue
			}
			n, _ := strconv.Atoi(m[2])
			vols = append(vols, vol{filepath.Join(dir, e.Name()), n})
		}
		sort.Slice(vols, func(i, j int) bool { return vols[i].n < vols[j].n })
		r := make([]string, len(vols))
		for i, v := range vols {
			r[i] = v.path
		}
		return r
	}

	// x.part1.rar / x.part01.rar
	if m := rePartRar.FindStringSubmatch(name); m != nil {
		vols := siblings(rePartRar, m[1])
		if len(vols) > 0 {
			return Set{First: vols[0], Volumes: vols}
		}
	}
	// x.7z.001
	if m := reNumbered.FindStringSubmatch(name); m != nil {
		vols := siblings(reNumbered, m[1])
		if len(vols) > 0 {
			return Set{First: vols[0], Volumes: vols}
		}
	}
	// old-style rar: x.rar + x.r00 ...
	if m := reOldRar.FindStringSubmatch(name); m != nil {
		first := filepath.Join(dir, m[1]+".rar")
		if fileExists(first) {
			return Set{First: first, Volumes: append([]string{first}, siblings(reOldRar, m[1])...)}
		}
	}
	if strings.EqualFold(filepath.Ext(name), ".rar") {
		base := name[:len(name)-4]
		return Set{First: path, Volumes: append([]string{path}, siblings(reOldRar, base)...)}
	}
	// split zip: x.zip + x.z01 ...
	if m := reZipSplit.FindStringSubmatch(name); m != nil {
		first := filepath.Join(dir, m[1]+".zip")
		if fileExists(first) {
			return Set{First: first, Volumes: append(siblings(reZipSplit, m[1]), first)}
		}
	}
	if strings.EqualFold(filepath.Ext(name), ".zip") {
		base := name[:len(name)-4]
		return Set{First: path, Volumes: append(siblings(reZipSplit, base), path)}
	}
	return Set{First: path, Volumes: []string{path}}
}

// LooksLikeVolume reports whether the name carries a split-volume suffix.
func LooksLikeVolume(name string) bool { return reSplitAny.MatchString(name) }

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
