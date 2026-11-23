// Package archive knows about archive file names: multi-volume sets,
// compound extensions (.tar.gz) and the "clean" base name of an archive.
package archive

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tidyunpack/internal/fsutil"
)

var (
	reNumbered = regexp.MustCompile(`(?i)^(.+)\.(\d{3})$`)        // x.7z.001
	rePartRar  = regexp.MustCompile(`(?i)^(.+)\.part(\d+)\.rar$`) // x.part1.rar
	reOldRar   = regexp.MustCompile(`(?i)^(.+)\.r(\d{2})$`)       // x.r00
	reZipSplit = regexp.MustCompile(`(?i)^(.+)\.z(\d{2})$`)       // x.z01
)

// streamExts are single-stream compressors; "x.tar<ext>" is a compressed tarball.
var streamExts = []string{".gz", ".bz2", ".xz", ".zst", ".lz", ".lzma", ".z"}

// MenuExtensions are the archive extensions offered in the Explorer context
// menu and the file picker.
var MenuExtensions = []string{
	".7z", ".zip", ".rar", ".tar", ".gz", ".tgz", ".bz2", ".tbz", ".tbz2", ".xz", ".txz",
	".zst", ".tzst", ".lzma", ".lz", ".iso", ".cab", ".arj", ".lzh", ".wim", ".001",
}

// NestedExtensions are the formats extracted again by continuous extraction:
// pure packing / compression formats only. Disk images and installers
// (.iso, .cab, .wim …) are usually wanted as they are, and a lone .001 is
// an incomplete split archive, so they are left alone.
var NestedExtensions = []string{
	".7z", ".zip", ".rar", ".tar", ".gz", ".tgz", ".bz2", ".tbz", ".tbz2",
	".xz", ".txz", ".zst", ".tzst", ".lz", ".lzma",
}

// IsNested reports whether a file is extracted again by continuous
// extraction (see NestedExtensions).
func IsNested(name string) bool {
	return slices.Contains(NestedExtensions, strings.ToLower(filepath.Ext(name)))
}

// Set is one logical archive (possibly multi-volume).
type Set struct {
	First   string   // path passed to 7z
	Volumes []string // all files belonging to the archive (incl. First)
}

// IsArchive reports whether a file name has a known archive extension.
func IsArchive(name string) bool {
	return slices.Contains(MenuExtensions, strings.ToLower(filepath.Ext(name)))
}

func stripVolumeSuffix(name string) string {
	if m := reNumbered.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// trimExt removes ext (case-insensitive) from name, unless nothing would be left.
func trimExt(name, ext string) (string, bool) {
	if ext == "" || len(ext) >= len(name) || !strings.EqualFold(name[len(name)-len(ext):], ext) {
		return name, false
	}
	return name[:len(name)-len(ext)], true
}

// BaseName returns the clean name used for the "archive-name" top folder:
// "x.tar.gz" -> "x", "x.part01.rar" -> "x", "x.7z.001" -> "x".
func BaseName(path string) string {
	name := filepath.Base(path)
	if m := rePartRar.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	name = stripVolumeSuffix(name)
	ext := filepath.Ext(name)
	name, ok := trimExt(name, ext)
	if ok && slices.Contains(streamExts, strings.ToLower(ext)) {
		name, _ = trimExt(name, ".tar") // x.tar.gz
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

// volumeScheme is one multi-volume naming convention.
type volumeScheme struct {
	re *regexp.Regexp // matches a numbered volume: group 1 = base, group 2 = number
	// head is the extension of a separately named main volume ("x.rar" next
	// to "x.r00"); "" when the numbered volumes include the first one.
	head     string
	headLast bool // the main volume is the last one (split zip)
}

var volumeSchemes = []volumeScheme{
	{re: rePartRar},                                // x.part1.rar, x.part2.rar …
	{re: reNumbered},                               // x.7z.001, x.7z.002 …
	{re: reOldRar, head: ".rar"},                   // x.rar, x.r00, x.r01 …
	{re: reZipSplit, head: ".zip", headLast: true}, // x.z01, x.z02 …, x.zip
}

func resolveOne(path string) Set {
	dir, name := filepath.Split(path)
	for _, s := range volumeSchemes {
		var base, first string
		if m := s.re.FindStringSubmatch(name); m != nil {
			base = m[1]
			if s.head != "" {
				first = filepath.Join(dir, base+s.head)
				if !fsutil.IsFile(first) {
					continue
				}
			}
		} else if b, ok := trimExt(name, s.head); ok {
			base, first = b, path // the main volume itself
		} else {
			continue
		}

		vols := numberedVolumes(dir, s.re, base)
		switch {
		case s.head == "":
			if len(vols) == 0 {
				continue
			}
			return Set{First: vols[0], Volumes: vols}
		case s.headLast:
			return Set{First: first, Volumes: append(vols, first)}
		default:
			return Set{First: first, Volumes: append([]string{first}, vols...)}
		}
	}
	return Set{First: path, Volumes: []string{path}}
}

// numberedVolumes lists the files in dir matching re with the given base,
// sorted by volume number.
func numberedVolumes(dir string, re *regexp.Regexp, base string) []string {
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
	slices.SortFunc(vols, func(a, b vol) int { return cmp.Compare(a.n, b.n) })
	paths := make([]string, len(vols))
	for i, v := range vols {
		paths[i] = v.path
	}
	return paths
}
