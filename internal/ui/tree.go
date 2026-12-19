package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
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
	var walk func(n *engine.Node, d int)
	walk = func(n *engine.Node, d int) {
		if len(out) > 5000 {
			return
		}
		out = append(out, treeRow{n, d})
		if n.Dir && t.open[n] {
			for _, c := range n.Children {
				walk(c, d+1)
			}
		}
	}
	walk(root, 0)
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

func (t *treeView) row(gtx C, th *Theme, r treeRow, d rowDeco) D {
	n := r.n
	return layout.Inset{Left: unit.Dp(16*r.depth + 4), Top: 3, Bottom: 3, Right: 6}.Layout(gtx, func(gtx C) D {
		return row(gtx,
			layout.Rigid(func(gtx C) D {
				sz := image.Pt(gtx.Dp(18), gtx.Dp(18))
				if !n.Dir || len(n.Children) == 0 {
					return D{Size: sz}
				}
				c := t.toggles[n]
				if c == nil {
					c = new(widget.Clickable)
					t.toggles[n] = c
				}
				return c.Layout(gtx, func(gtx C) D {
					ic := icChevR
					if t.open[n] {
						ic = icChevD
					}
					return icon(gtx, ic, colMuted, 18)
				})
			}),
			hgap(4),
			layout.Rigid(func(gtx C) D {
				if d.check == nil {
					return D{}
				}
				return layout.Inset{Right: 8}.Layout(gtx, func(gtx C) D { return th.Checkbox(gtx, d.check, "") })
			}),
			layout.Rigid(func(gtx C) D {
				if d.noIcon {
					return D{Size: image.Pt(gtx.Dp(18), gtx.Dp(18))}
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
				return icon(gtx, ic, c, 18)
			}),
			hgap(8),
			layout.Flexed(1, func(gtx C) D {
				label := d.label
				if label == "" {
					label = n.Name
				}
				if n.Truncated && t.open[n] {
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
	})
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
