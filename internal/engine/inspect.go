package engine

import (
	"context"
	"path"
	"sort"
	"strings"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/sevenzip"
)

// Inspect analyzes an archive from its listing, without extracting it, so
// the result can be previewed. Compressed tarballs are looked into.
func Inspect(ctx context.Context, exe string, set archive.Set, password string) (Analysis, error) {
	entries, err := sevenzip.List(ctx, exe, set.First, password)
	if err != nil {
		return Analysis{}, err
	}
	if archive.IsStreamWrapper(set.First) && len(entries) == 1 && !entries[0].Dir &&
		strings.EqualFold(path.Ext(entries[0].Path), ".tar") {
		if inner, err := sevenzip.ListInnerTar(ctx, exe, set.First, password); err == nil {
			entries = inner
		} else if ctx.Err() != nil {
			return Analysis{}, err
		}
	}
	return FromEntries(entries)
}

// FromEntries builds an Analysis from archive entries.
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
	count := 0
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
		if count >= maxNodes {
			pn.Truncated = true // folders are kept, files beyond the budget are not
			continue
		}
		count++
		pn.Children = append(pn.Children, &Node{Name: name, Size: e.Size})
	}
	sortTree(root)
	return classify(root)
}

func split(p string) (parent, name string) {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i], p[i+1:]
	}
	return "", p
}

func sortTree(n *Node) {
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	for _, c := range n.Children {
		if c.Dir {
			sortTree(c)
		}
	}
}
