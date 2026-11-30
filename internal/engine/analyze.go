package engine

import (
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
)

// Node is a directory tree entry, used for display in the preview.
type Node struct {
	Name     string
	Dir      bool
	Size     int64
	Children []*Node
	// Truncated: the folder has more entries than Children lists. It is for
	// display only: classification always sees complete levels.
	Truncated bool
}

// Analysis describes the extracted content.
type Analysis struct {
	Shape config.Shape
	// Chain is the list of single-directory wrapper levels, outermost first:
	// for A/B/{x,y} it is [A, B]. Empty for single file / multiple items.
	Chain []string
	// Root is the content tree (children = top level entries). From Inspect
	// it is the preview tree (see prune); from Analyze it holds the wrapper
	// chain only, with the payload marked Truncated.
	Root *Node
	// Encrypted: extracting takes a password (set by Inspect only).
	Encrypted bool
}

// maxNodes is about the number of entries a preview tree shows (see prune).
const maxNodes = 4000

// Analyze classifies the extracted content of dir. It walks down the wrapper
// chain only, reading at most two entries of each level (enough to tell a
// single folder from anything else), so the result does not depend on how
// much content there is.
func Analyze(dir string) (Analysis, error) {
	root := &Node{Dir: true}
	for n, path := root, dir; ; {
		es, err := readUpTo(path, 2)
		if err != nil {
			return Analysis{}, err
		}
		for _, e := range es {
			n.Children = append(n.Children, &Node{Name: e.Name(), Dir: e.IsDir()})
		}
		if len(es) != 1 || !es[0].IsDir() {
			break
		}
		n, path = n.Children[0], filepath.Join(path, es[0].Name())
	}
	a, err := classify(root)
	if err != nil {
		return a, err
	}
	// the entries read below the chain are only a sample: do not list them
	p := Payload(a)
	p.Children, p.Truncated = nil, true
	return a, nil
}

// readUpTo returns at most n entries of dir, in no particular order.
func readUpTo(dir string, n int) ([]os.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	es, err := f.ReadDir(n)
	if err == io.EOF {
		err = nil
	}
	return es, err
}

// classify derives shape and wrapper chain from a content tree. The levels
// it looks at must be complete; a Truncated level counts as several entries,
// so that no content is left out of the payload.
func classify(root *Node) (Analysis, error) {
	if len(root.Children) == 0 && !root.Truncated {
		return Analysis{}, errors.New(i18n.T("The archive is empty"))
	}
	a := Analysis{Root: root}
	if len(root.Children) > 1 || root.Truncated {
		a.Shape = config.ShapeMultiple
		return a, nil
	}
	top := root.Children[0]
	if !top.Dir {
		a.Shape = config.ShapeSingleFile
		return a, nil
	}
	for n := top; ; {
		a.Chain = append(a.Chain, n.Name)
		if len(n.Children) == 1 && n.Children[0].Dir && !n.Truncated {
			n = n.Children[0]
			continue
		}
		break
	}
	if len(a.Chain) >= 2 {
		a.Shape = config.ShapeNested
	} else {
		a.Shape = config.ShapeSingleDir
	}
	return a, nil
}

// compareEntries is the display order of a tree level: folders first, then
// case-insensitive by name.
func compareEntries(aDir, bDir bool, aName, bName string) int {
	if aDir != bDir {
		if aDir {
			return -1
		}
		return 1
	}
	return cmp.Compare(strings.ToLower(aName), strings.ToLower(bName))
}

// prune cuts the tree of a down to about limit entries for display, level by
// level, so shallow entries are kept before deeper ones. The wrapper chain and
// the payload's own entries are always kept in full: the preview counts and
// checks them. A folder that loses entries is marked Truncated.
func prune(a Analysis, limit int) {
	full := map[*Node]bool{a.Root: true}
	for n, i := a.Root, 0; i < len(a.Chain) && len(n.Children) == 1; i++ {
		n = n.Children[0]
		full[n] = true
	}
	budget := limit
	queue := []*Node{a.Root}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if !full[n] && len(n.Children) > max(budget, 0) {
			n.Children = n.Children[:max(budget, 0)]
			n.Truncated = true
		}
		budget -= len(n.Children)
		for _, c := range n.Children {
			if c.Dir {
				queue = append(queue, c)
			}
		}
	}
}

// Keep says which wrapper levels survive: the archive-name level and each
// level of Analysis.Chain.
type Keep struct {
	Archive bool
	Levels  []bool
}

// KeepFor translates a configured action to concrete levels.
func KeepFor(act config.Action, chainLen int) Keep {
	k := Keep{Levels: make([]bool, chainLen)}
	set := func(v bool) {
		for i := range k.Levels {
			k.Levels[i] = v
		}
	}
	switch act {
	case config.ActParent:
		k.Archive = true
		set(true)
	case config.ActHere:
		set(true)
	case config.ActParentOnly:
		k.Archive = true
	case config.ActTopOnly:
		if chainLen > 0 {
			k.Levels[0] = true
		}
	case config.ActNoFolders, config.ActAsk:
	}
	return k
}

// Components returns the directory names created above the payload.
func (k Keep) Components(archiveName string, chain []string) []string {
	var c []string
	if k.Archive {
		c = append(c, archiveName)
	}
	for i, name := range chain {
		if i < len(k.Levels) && k.Levels[i] {
			c = append(c, name)
		}
	}
	return c
}

// Preview returns the folders created above the payload and the number of
// payload entries, for showing the result of a Keep choice.
func Preview(k Keep, archiveName string, a Analysis) (components []string, entries int) {
	if p := Payload(a); p != nil {
		entries = len(p.Children)
	}
	return k.Components(archiveName, a.Chain), entries
}

// Equal reports whether two Keep values are the same.
func (k Keep) Equal(o Keep) bool {
	return k.Archive == o.Archive && slices.Equal(k.Levels, o.Levels)
}

// Payload is the node whose children are the actual content.
func Payload(a Analysis) *Node {
	n := a.Root
	for range a.Chain {
		if len(n.Children) != 1 {
			return n
		}
		n = n.Children[0]
	}
	return n
}
