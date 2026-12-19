package ui

import (
	"image"
	"image/color"
	"slices"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"tidyunpack/internal/engine"
)

// Gio (and gio-x) has no tree widget; this is a small one on top of
// widget.List: rows are flattened from expanded nodes, decorations come from
// a callback so the same view serves the archive tree and the result tree.

type badgeKind int

const (
	badgeNone badgeKind = iota
	badgeNew
	badgeExists
	badgeOnDisk // result tree: already in the destination (no badge, dimmed)
	badgeSource // result tree: the archive itself, in the destination
	badgeDelete // ... and deleted after the extraction
	badgeMore   // result tree: "…" row for the existing entries not shown
)

// rowDeco decorates one tree row.
type rowDeco struct {
	check  *widget.Bool // checkbox before the icon (wrapper levels)
	icon   *widget.Icon // default: folder / file
	iconC  color.NRGBA
	label  string // default: node name
	dim    bool   // dropped level
	strike bool   // strike the label through
	noIcon bool   // leave the icon's place empty
	noSize bool   // no file size
	strong bool
	badge  string
	kind   badgeKind
}

type treeView struct {
	list    widget.List
	checks  bool // reserve a checkbox column on the left (set by the owner)
	open    map[*engine.Node]bool
	toggles map[*engine.Node]*widget.Clickable
}

func newTreeView() *treeView {
	t := &treeView{open: map[*engine.Node]bool{}, toggles: map[*engine.Node]*widget.Clickable{}}
	t.list.Axis = layout.Vertical
	return t
}

// expand opens n (used for the wrapper chain so the interesting part shows).
func (t *treeView) expand(n *engine.Node) { t.open[n] = true }

type treeRow struct {
	n     *engine.Node
	depth int
	// last[k]: the row's ancestor at depth k+1 (the row itself for
	// k = depth-1) is the last child of its parent
	last []bool
}

// update applies expand / collapse clicks from the previous frame. It runs
// before the rows are flattened, so the change is visible in this frame.
func (t *treeView) update(gtx C) {
	for n, c := range t.toggles {
		if c.Clicked(gtx) {
			t.open[n] = !t.open[n]
		}
	}
}

func (t *treeView) rows(root *engine.Node) []treeRow {
	var out []treeRow
	var walk func(n *engine.Node, d int, last []bool)
	walk = func(n *engine.Node, d int, last []bool) {
		if len(out) > 5000 {
			return
		}
		out = append(out, treeRow{n, d, last})
		if n.Dir && (d == 0 || t.open[n]) { // the top level is always open
			for i, c := range n.Children {
				walk(c, d+1, append(slices.Clip(last), i == len(n.Children)-1))
			}
		}
	}
	walk(root, 0, nil)
	return out
}

func (t *treeView) Layout(gtx C, th *Theme, root *engine.Node, deco func(*engine.Node) rowDeco) D {
	t.update(gtx)
	rows := t.rows(root)
	gtx.Constraints.Min = gtx.Constraints.Max
	return th.list(gtx, &t.list, len(rows), func(gtx C, i int) D {
		return t.row(gtx, th, rows[i], deco(rows[i].n))
	})
}

// Row geometry (dp), from the left: padding, the checkbox column (trees with
// checkboxes), the indent, then the icon. A level indents by half an icon and
// a branch, so the tree line of a folder's children runs down from the middle
// of its icon and branches off to each child's icon.
const (
	padDp      = 4
	checkColDp = 24 // checkbox 16 + gap 8
	iconDp     = 18
	branchDp   = 12 // tree line to icon, the last tipGapDp left empty
	tipGapDp   = 2
	indentDp   = iconDp/2 + branchDp
	chevDp     = 14 // chevron drawn on a foldable folder's icon
)

// iconX is where the icon of a row at depth d starts.
func (t *treeView) iconX(d int) unit.Dp {
	x := unit.Dp(padDp + indentDp*d)
	if t.checks {
		x += checkColDp
	}
	return x
}

// foldable reports whether the row is a folder that can be opened or closed
// (a click on it does). The top level is always open.
func foldable(r treeRow) bool { return r.depth > 0 && r.n.Dir && len(r.n.Children) > 0 }

func (t *treeView) row(gtx C, th *Theme, r treeRow, d rowDeco) D {
	// the lines go under the row: record it first to know its height
	m := op.Record(gtx.Ops)
	dims := t.rowContent(gtx, th, r, d)
	call := m.Stop()
	t.lines(gtx, r, dims.Size.Y)
	call.Add(gtx.Ops)
	return dims
}

// lines draws the tree lines of a row of height h: the lines of its
// ancestors that have siblings below, its own line from its parent (down to
// the middle only for a last child) and the branch to its icon.
func (t *treeView) lines(gtx C, r treeRow, h int) {
	if r.depth == 0 {
		return
	}
	w := max(1, gtx.Dp(1))
	fill := func(x0, y0, x1, y1 int) {
		if x1 > x0 && y1 > y0 {
			paint.FillShape(gtx.Ops, colBorderHi, clip.Rect{Min: image.Pt(x0, y0), Max: image.Pt(x1, y1)}.Op())
		}
	}
	// the tree line of the children of depth k: under the middle of its icons
	lineX := func(k int) int { return gtx.Dp(t.iconX(k)+iconDp/2) - w/2 }
	for k := range r.depth - 1 {
		if !r.last[k] {
			fill(lineX(k), 0, lineX(k)+w, h)
		}
	}
	own := r.depth - 1
	x, y := lineX(own), h/2-w/2 // y: top of the branch
	fill(x, 0, x+w, y+w)
	if !r.last[own] {
		fill(x, y+w, x+w, h)
	}
	fill(x, y, gtx.Dp(t.iconX(r.depth)-tipGapDp), y+w)
}

func (t *treeView) rowContent(gtx C, th *Theme, r treeRow, d rowDeco) D {
	n := r.n
	inner := func(gtx C) D {
		return layout.Inset{Top: 3, Bottom: 3, Right: 6}.Layout(gtx, func(gtx C) D {
			return t.rowItems(gtx, th, r, d)
		})
	}
	return layout.Inset{Left: padDp}.Layout(gtx, func(gtx C) D {
		return row(gtx,
			layout.Rigid(func(gtx C) D {
				if !t.checks {
					return D{}
				}
				w := gtx.Dp(checkColDp)
				if d.check == nil {
					return D{Size: image.Pt(w, 0)}
				}
				cd := th.Checkbox(gtx, d.check, "")
				cd.Size.X = max(cd.Size.X, w)
				return cd
			}),
			layout.Flexed(1, func(gtx C) D {
				if !foldable(r) {
					return inner(gtx)
				}
				c := t.toggles[n]
				if c == nil {
					c = new(widget.Clickable)
					t.toggles[n] = c
				}
				return c.Layout(gtx, func(gtx C) D {
					dims := inner(gtx)
					defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
					pointer.CursorPointer.Add(gtx.Ops)
					return dims
				})
			}),
		)
	})
}

// rowItems lays out a row after the checkbox column: indent, icon (with the
// chevron of a foldable folder on it), label, badge and size.
func (t *treeView) rowItems(gtx C, th *Theme, r treeRow, d rowDeco) D {
	n := r.n
	return row(gtx,
		hgap(unit.Dp(indentDp*r.depth)),
		layout.Rigid(func(gtx C) D {
			if d.noIcon {
				return D{Size: image.Pt(gtx.Dp(iconDp), gtx.Dp(iconDp))}
			}
			ic, c := d.icon, d.iconC
			if ic == nil {
				ic, c = icFile, colFaint
				if n.Dir {
					ic, c = icFolder, colFolder
				}
			}
			if d.dim {
				c = colBorderHi
			}
			dims := icon(gtx, ic, c, iconDp)
			if foldable(r) {
				// on the folder's body, below its tab: about (9, 9.75) of 18
				ch := icChevR
				if t.open[n] {
					ch = icChevD
				}
				off := image.Pt(gtx.Dp(iconDp/2-chevDp/2), gtx.Dp(unit.Dp(iconDp)*0.54-chevDp/2))
				st := op.Offset(off).Push(gtx.Ops)
				icon(gtx, ch, colSurface, chevDp)
				st.Pop()
			}
			return dims
		}),
		hgap(8),
		layout.Flexed(1, func(gtx C) D {
			label := d.label
			if label == "" {
				label = n.Name
			}
			if n.Truncated && (r.depth == 0 || t.open[n]) {
				label += "  " + T("(too many entries, showing a part)")
			}
			fg := colText
			if d.dim {
				fg = colFaint
			}
			return row(gtx,
				layout.Flexed(1, func(gtx C) D {
					l := th.Text(13.5, fg, label)
					l.MaxLines = 1
					if d.strong {
						l.Font.Weight = font.Medium
					}
					if !d.strike {
						return l.Layout(gtx)
					}
					// Gio text has no strikethrough: draw it at the text's own width
					minX := gtx.Constraints.Min.X
					gtx.Constraints.Min.X = 0
					dims := l.Layout(gtx)
					y := dims.Size.Y - dims.Baseline - gtx.Sp(13.5)*3/10
					r := clip.Rect{Min: image.Pt(0, y), Max: image.Pt(dims.Size.X, y+max(1, gtx.Dp(1)))}
					paint.FillShape(gtx.Ops, fg, r.Op())
					dims.Size.X = max(dims.Size.X, minX)
					return dims
				}),
				layout.Rigid(func(gtx C) D {
					if d.badge == "" {
						return D{}
					}
					return layout.Inset{Left: 8}.Layout(gtx, func(gtx C) D { return th.Badge(gtx, d.kind, d.badge) })
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			if n.Dir || d.noSize {
				return D{}
			}
			return layout.Inset{Left: 10}.Layout(gtx, th.Small(humanSize(n.Size)).Layout)
		}),
	)
}

// Badge draws a small pill label, sized to its label whatever the parent's
// minimum constraints.
func (t *Theme) Badge(gtx C, kind badgeKind, label string) D {
	gtx.Constraints.Min = image.Point{}
	bg, fg := colAccentSoft, colAccent
	switch kind {
	case badgeExists:
		bg, fg = colWarnBg, colWarn
	case badgeSource:
		bg, fg = colHover, colMuted
	case badgeDelete:
		bg, fg = colDangerBg, colDanger
	}
	return surface(gtx, bg, color.NRGBA{}, 5, layout.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}, func(gtx C) D {
		l := t.Text(11.5, fg, label)
		l.Font.Weight = font.Medium
		return l.Layout(gtx)
	})
}
