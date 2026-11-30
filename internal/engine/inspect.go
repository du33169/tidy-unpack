package engine

import (
	"context"
	"errors"
	"slices"
	"strings"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/sevenzip"
)

// Inspect analyzes an archive from its listing ("7z l"), without extracting
// anything, so the result can be previewed. The listing is returned for
// FindPassword; when the names are encrypted (sevenzip.ErrPassword without a
// password) it has HeadersEncrypted set.
func Inspect(ctx context.Context, exe string, set archive.Set, password string) (Analysis, sevenzip.Listing, error) {
	entries, err := sevenzip.List(ctx, exe, set.First, password)
	if err != nil {
		var l sevenzip.Listing
		if errors.Is(err, sevenzip.ErrPassword) && password == "" {
			l.HeadersEncrypted = true
		}
		return Analysis{}, l, err
	}
	l := sevenzip.Listing{Entries: entries}
	an, err := FromEntries(entries)
	an.Encrypted = l.NeedsPassword()
	return an, l, err
}

// FindPassword looks for the password of an encrypted archive in the password
// book; sevenzip.ErrPassword means automatic tries are off, no password in it
// works, or they cannot be tested quickly (l.Testable). Other errors mean the
// passwords could not be tested (see sevenzip.FindPassword).
func FindPassword(ctx context.Context, exe, archivePath string, l sevenzip.Listing, book config.PasswordBookSettings) (string, error) {
	if !book.AutoTry() {
		return "", sevenzip.ErrPassword
	}
	return sevenzip.FindPassword(ctx, exe, archivePath, l, book.Passwords, book.MaxConcurrency)
}

// FromEntries builds an Analysis from archive entries. The content is
// classified on the complete tree, then the tree is cut down for display.
func FromEntries(entries []sevenzip.Entry) (Analysis, error) {
	root := &Node{Dir: true}
	dirs := map[string]*Node{"": root}
	var get func(p string) *Node
	get = func(p string) *Node {
		if n, ok := dirs[strings.ToLower(p)]; ok {
			return n
		}
		parent, name := split(p)
		n := &Node{Name: name, Dir: true}
		dirs[strings.ToLower(p)] = n
		pn := get(parent)
		pn.Children = append(pn.Children, n)
		return n
	}
	for _, e := range entries {
		p := strings.Trim(strings.ReplaceAll(e.Path, `\`, "/"), "/")
		if p == "" || p == "." {
			continue
		}
		if e.Dir {
			get(p)
			continue
		}
		parent, name := split(p)
		pn := get(parent)
		pn.Children = append(pn.Children, &Node{Name: name, Size: e.Size})
	}
	sortTree(root)
	a, err := classify(root)
	if err != nil {
		return a, err
	}
	prune(a, maxNodes)
	return a, nil
}

func split(p string) (parent, name string) {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i], p[i+1:]
	}
	return "", p
}

func sortTree(n *Node) {
	slices.SortFunc(n.Children, func(a, b *Node) int {
		return compareEntries(a.Dir, b.Dir, a.Name, b.Name)
	})
	for _, c := range n.Children {
		if c.Dir {
			sortTree(c)
		}
	}
}
