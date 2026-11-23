// Package fsutil holds tiny file system helpers shared by several packages.
package fsutil

import "os"

// Exists reports whether anything (file, directory, link) exists at p.
func Exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// IsFile reports whether p exists and is not a directory.
func IsFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
