package engine

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
)

// Node is a directory tree entry, used for display in the "ask" dialog.
type Node struct {
	Name      string
	Dir       bool
	Size      int64
	Children  []*Node
	Truncated bool // children list was cut off
}

// Analysis describes the extracted content.
type Analysis struct {
	Shape config.Shape
	// Chain is the list of single-directory wrapper levels, outermost first:
	// for A/B/{x,y} it is [A, B]. Empty for single file / multiple items.
	Chain []string
	Root  *Node // tree of the extracted root (children = top level entries)
	// Encrypted: extracting takes a password (set by Inspect only).
	Encrypted bool
}

const maxNodes = 4000

// Analyze classifies the content of dir.
func Analyze(dir string) (Analysis, error) {
	budget := maxNodes
	return classify(scan(dir, "", &budget))
}

// classify derives shape and wrapper chain from a content tree.
func classify(root *Node) (Analysis, error) {
	if len(root.Children) == 0 {
		return Analysis{}, errors.New(i18n.T("The archive is empty"))
	}
	a := Analysis{Root: root}
	if len(root.Children) > 1 {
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

func scan(path, name string, budget *int) *Node {
	n := &Node{Name: name, Dir: true}
	entries, err := os.ReadDir(path)
	if err != nil {
		return n
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return compareEntries(a.IsDir(), b.IsDir(), a.Name(), b.Name())
	})
	for _, e := range entries {
		if *budget <= 0 {
			n.Truncated = true
			break
		}
		*budget--
		if e.IsDir() {
			n.Children = append(n.Children, scan(filepath.Join(path, e.Name()), e.Name(), budget))
		} else {
			c := &Node{Name: e.Name()}
			if info, err := e.Info(); err == nil {
				c.Size = info.Size()
			}
			n.Children = append(n.Children, c)
		}
	}
	return n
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
