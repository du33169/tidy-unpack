package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(err)
	}
	return ic
}

var (
	icSettings = mustIcon(icons.ActionSettings)
	icRules    = mustIcon(icons.ImageTune)
	icInfo     = mustIcon(icons.ActionInfoOutline)
	icFolder   = mustIcon(icons.FileFolder)
	icFile     = mustIcon(icons.EditorInsertDriveFile)
	icChevR    = mustIcon(icons.NavigationChevronRight)
	icChevD    = mustIcon(icons.HardwareKeyboardArrowDown)
	icBook     = mustIcon(icons.ActionBook)
	icKey      = mustIcon(icons.CommunicationVPNKey)
	icLock     = mustIcon(icons.ActionLock)
	icLockOpen = mustIcon(icons.ActionLockOpen)
	icCheck    = mustIcon(icons.NavigationCheck)
	icUnarch   = mustIcon(icons.ContentUnarchive)
	icOK       = mustIcon(icons.ActionCheckCircle)
	icErr      = mustIcon(icons.AlertError)
	icArchive  = mustIcon(icons.ContentArchive)
	icOpen     = mustIcon(icons.FileFolderOpen)
	icClose    = mustIcon(icons.NavigationClose)
)

// disabledTag is the target of the areas drawn by notAllowed; no one reads it.
var disabledTag = new(bool)

// notAllowed shows the "not allowed" cursor over a disabled control of size
// d.Size, drawn over it (like a Clickable: wheel scrolling still reaches a list
// around it). Controls call it deferred, with their named result:
//
//	defer notAllowed(gtx, &d)
//
// A Gio cursor needs an input area, hence the event.Op. A dialog disables the
// whole page too; its scrim covers these areas (see modalHost.Layout).
func notAllowed(gtx C, d *D) {
	if gtx.Enabled() {
		return
	}
	defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
	pointer.CursorNotAllowed.Add(gtx.Ops)
	event.Op(gtx.Ops, disabledTag)
}

// IconButton is a small borderless icon button.
func (t *Theme) IconButton(gtx C, clk *widget.Clickable, ic *widget.Icon, size unit.Dp) (d D) {
	defer notAllowed(gtx, &d)
	gtx.Constraints.Min = image.Point{}
	return clk.Layout(gtx, func(gtx C) D {
		return layout.Background{}.Layout(gtx,
			func(gtx C) D {
				sz := gtx.Constraints.Min
				if clk.Hovered() {
					fillRRect(gtx, sz, gtx.Dp(6), colRail)
				}
				defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
				pointer.CursorPointer.Add(gtx.Ops)
				return D{Size: sz}
			},
			func(gtx C) D {
				return layout.UniformInset(4).Layout(gtx, func(gtx C) D { return icon(gtx, ic, colMuted, size) })
			})
	})
}

// ---- Buttons ------------------------------------------------------------

type btnKind int

const (
	btnPrimary btnKind = iota
	btnSecondary
	btnGhost
	btnDanger
)

func (t *Theme) Button(gtx C, clk *widget.Clickable, kind btnKind, label string) (d D) {
	defer notAllowed(gtx, &d)
	enabled := gtx.Enabled()
	gtx.Constraints.Min = image.Point{} // buttons size to their label
	return clk.Layout(gtx, func(gtx C) D {
		var bg, fg, border color.NRGBA
		hover := clk.Hovered() && enabled
		switch kind {
		case btnPrimary:
			bg, fg = colAccent, colOnAccent
			if hover {
				bg = colAccentHi
			}
		case btnDanger:
			bg, fg, border = colSurface, colDanger, colBorderHi
			if hover {
				bg = colDangerBg
			}
		case btnSecondary:
			bg, fg, border = colSurface, colText, colBorderHi
			if hover {
				bg = colHover
			}
		case btnGhost:
			fg = colAccent
			if hover {
				bg = colAccentSoft
			}
		}
		if !enabled {
			fg = colFaint
			if kind == btnPrimary {
				bg = colDisabledBg
				fg = colOnAccent
			}
		}
		return layout.Background{}.Layout(gtx,
			func(gtx C) D {
				sz := gtx.Constraints.Min
				r := gtx.Dp(7)
				if bg.A != 0 {
					fillRRect(gtx, sz, r, bg)
				}
				if border.A != 0 {
					strokeRRect(gtx, sz, r, float32(gtx.Dp(1)), border)
				}
				if enabled {
					defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
					pointer.CursorPointer.Add(gtx.Ops)
				}
				return D{Size: sz}
			},
			func(gtx C) D {
				return layout.Inset{Top: 7, Bottom: 7, Left: 14, Right: 14}.Layout(gtx, func(gtx C) D {
					l := t.Text(13.5, fg, label)
					l.Font.Weight = font.Medium
					l.MaxLines = 1
					return l.Layout(gtx)
				})
			})
	})
}

// ---- Navigation rail item -----------------------------------------------

func (t *Theme) NavItem(gtx C, clk *widget.Clickable, ic *widget.Icon, label string, selected bool) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return clk.Layout(gtx, func(gtx C) D {
		bg := color.NRGBA{}
		fg := colMuted
		if selected {
			bg, fg = colSurface, colText
		} else if clk.Hovered() {
			bg = colNavHover
		}
		return surface(gtx, bg, color.NRGBA{}, 8, layout.Inset{Top: 9, Bottom: 9, Left: 12, Right: 12}, func(gtx C) D {
			icCol := fg
			if selected {
				icCol = colAccent
			}
			return row(gtx,
				layout.Rigid(func(gtx C) D { return icon(gtx, ic, icCol, 18) }),
				hgap(10),
				layout.Rigid(func(gtx C) D {
					l := t.Text(14, fg, label)
					if selected {
						l.Font.Weight = font.Medium
					}
					return l.Layout(gtx)
				}),
			)
		})
	})
}

// ---- Radio options ------------------------------------------------------

// Radio draws one option of an Enum group with an optional description.
func (t *Theme) Radio(gtx C, enum *widget.Enum, key, label, desc string) (d D) {
	defer notAllowed(gtx, &d)
	enabled := gtx.Enabled()
	return enum.Layout(gtx, key, func(gtx C) D {
		selected := enum.Value == key
		hovered, _ := enum.Hovered()
		return layout.Inset{Top: 5, Bottom: 5}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Start}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 2}.Layout(gtx, func(gtx C) D {
						return radioMark(gtx, selected, enabled, hovered == key && enabled)
					})
				}),
				hgap(10),
				layout.Flexed(1, func(gtx C) D {
					fg := colText
					if !enabled {
						fg = colFaint
					}
					return col(gtx,
						layout.Rigid(t.Text(14, fg, label).Layout),
						layout.Rigid(func(gtx C) D {
							if desc == "" {
								return D{}
							}
							return t.Small(desc).Layout(gtx)
						}),
					)
				}),
			)
		})
	})
}

func radioMark(gtx C, selected, enabled, hover bool) D {
	s := gtx.Dp(16)
	sz := image.Pt(s, s)
	ring := colBorderHi
	if hover {
		ring = colAccent
	}
	fill := colAccent
	if !enabled {
		fill = colFaint
	}
	if selected {
		func() {
			defer clip.Ellipse{Max: sz}.Push(gtx.Ops).Pop()
			paint.Fill(gtx.Ops, fill)
		}()
		in := gtx.Dp(5)
		defer clip.Ellipse{Min: image.Pt(in, in), Max: image.Pt(s-in, s-in)}.Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, colSurface)
	} else {
		paint.FillShape(gtx.Ops, ring, clip.Stroke{Path: clip.Ellipse{Min: image.Pt(1, 1), Max: image.Pt(s-1, s-1)}.Path(gtx.Ops), Width: float32(gtx.Dp(1.5))}.Op())
	}
	return D{Size: sz}
}

// ---- Checkbox -----------------------------------------------------------

func (t *Theme) Checkbox(gtx C, b *widget.Bool, label string) (d D) {
	defer notAllowed(gtx, &d)
	enabled := gtx.Enabled()
	return b.Layout(gtx, func(gtx C) D {
		return row(gtx,
			layout.Rigid(func(gtx C) D { return checkMark(gtx, b.Value, enabled, b.Hovered()) }),
			layout.Rigid(func(gtx C) D {
				if label == "" {
					return D{}
				}
				fg := colText
				if !enabled {
					fg = colFaint
				}
				return layout.Inset{Left: 8}.Layout(gtx, t.Text(14, fg, label).Layout)
			}),
		)
	})
}

func checkMark(gtx C, checked, enabled, hover bool) D {
	s := gtx.Dp(16)
	sz := image.Pt(s, s)
	r := gtx.Dp(4)
	if checked {
		c := colAccent
		if !enabled {
			c = colFaint
		}
		fillRRect(gtx, sz, r, c)
		in := gtx.Dp(1)
		g := gtx
		g.Constraints = layout.Exact(image.Pt(s-2*in, s-2*in))
		st := offset(gtx, in, in)
		icCheck.Layout(g, colOnAccent)
		st.Pop()
	} else {
		fillRRect(gtx, sz, r, colSurface)
		c := colBorderHi
		if hover && enabled {
			c = colAccent
		}
		strokeRRect(gtx, sz, r, float32(gtx.Dp(1.5)), c)
	}
	return D{Size: sz}
}

// ---- Switch -------------------------------------------------------------

func (t *Theme) Switch(gtx C, b *widget.Bool) (d D) {
	defer notAllowed(gtx, &d)
	s := material.Switch(t.Theme, b, "")
	s.Color.Enabled = colAccent
	s.Color.Disabled = colSurface
	s.Color.Track = colBorderHi
	return s.Layout(gtx)
}

// SwitchRow: label + description on the left, switch on the right.
func (t *Theme) SwitchRow(gtx C, b *widget.Bool, label, desc string) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			return col(gtx,
				layout.Rigid(t.Body(label).Layout),
				layout.Rigid(func(gtx C) D {
					if desc == "" {
						return D{}
					}
					return t.Small(desc).Layout(gtx)
				}),
			)
		}),
		hgap(12),
		layout.Rigid(func(gtx C) D { return t.Switch(gtx, b) }),
	)
}

// ---- Segmented control --------------------------------------------------

type segment struct{ Key, Label string }

func (t *Theme) Segmented(gtx C, enum *widget.Enum, segs []segment) (d D) {
	defer notAllowed(gtx, &d)
	enabled := gtx.Enabled()
	return surface(gtx, colRail, color.NRGBA{}, 8, layout.UniformInset(3), func(gtx C) D {
		children := make([]layout.FlexChild, len(segs))
		for i, s := range segs {
			s := s
			children[i] = layout.Rigid(func(gtx C) D {
				return enum.Layout(gtx, s.Key, func(gtx C) D {
					sel := enum.Value == s.Key
					if enabled && !sel {
						pointer.CursorPointer.Add(gtx.Ops)
					}
					bg, fg := color.NRGBA{}, colMuted
					if sel {
						bg, fg = colSurface, colText
					}
					if !enabled {
						fg = colFaint
					}
					return surface(gtx, bg, color.NRGBA{}, 6, layout.Inset{Top: 5, Bottom: 5, Left: 12, Right: 12}, func(gtx C) D {
						l := t.Text(13, fg, s.Label)
						if sel {
							l.Font.Weight = font.Medium
						}
						return l.Layout(gtx)
					})
				})
			})
		}
		return layout.Flex{}.Layout(gtx, children...)
	})
}

// SegmentedRow lays out a title with a segmented control: on the same line
// when both fit, otherwise the control goes on the next line; the control is
// always right-aligned. The selected option's description (if any) is shown
// below.
func (t *Theme) SegmentedRow(gtx C, title layout.Widget, enum *widget.Enum, segs []segment, desc string) D {
	return t.controlRow(gtx, title, func(gtx C) D { return t.Segmented(gtx, enum, segs) }, desc)
}

// controlRow is the layout of SegmentedRow for any control whose size does
// not depend on the constraints.
func (t *Theme) controlRow(gtx C, title, control layout.Widget, desc string) D {
	w := gtx.Constraints.Max.X

	// measure the control at its natural width; it does not depend on the constraints
	sgtx := gtx
	sgtx.Constraints = layout.Constraints{Max: image.Pt(1<<24, gtx.Constraints.Max.Y)}
	m := op.Record(gtx.Ops)
	sd := control(sgtx)
	segCall := m.Stop()

	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	m = op.Record(gtx.Ops)
	td := title(tgtx)
	titleCall := m.Stop()

	var h int
	if td.Size.X+gtx.Dp(16)+sd.Size.X <= w {
		h = max(td.Size.Y, sd.Size.Y)
		st := offset(gtx, 0, (h-td.Size.Y)/2)
		titleCall.Add(gtx.Ops)
		st.Pop()
		st = offset(gtx, w-sd.Size.X, (h-sd.Size.Y)/2)
		segCall.Add(gtx.Ops)
		st.Pop()
	} else {
		titleCall.Add(gtx.Ops)
		y := td.Size.Y + gtx.Dp(8)
		st := offset(gtx, max(w-sd.Size.X, 0), y) // still right-aligned
		segCall.Add(gtx.Ops)
		st.Pop()
		h = y + sd.Size.Y
	}

	if desc != "" {
		dgtx := gtx
		dgtx.Constraints.Min = image.Point{}
		y := h + gtx.Dp(6)
		st := offset(gtx, 0, y)
		dd := t.Muted(desc).Layout(dgtx)
		st.Pop()
		h = y + dd.Size.Y
	}
	return D{Size: image.Pt(w, h)}
}

// ---- Progress bar -------------------------------------------------------

// Progress draws a thin bar; pct < 0 draws an indeterminate (half) bar.
func Progress(gtx C, pct int, col color.NRGBA) D {
	h := gtx.Dp(4)
	w := gtx.Constraints.Max.X
	fillRRect(gtx, image.Pt(w, h), h/2, colRail)
	fw := w * pct / 100
	if pct < 0 {
		fw = w
		col.A = 0x70
	}
	if fw > 0 {
		fillRRect(gtx, image.Pt(fw, h), h/2, col)
	}
	return D{Size: image.Pt(w, h)}
}

// ---- Text field ---------------------------------------------------------

func (t *Theme) Field(gtx C, ed *widget.Editor, hint string) D {
	return t.field(gtx, ed, hint, 10)
}

// field is Field with the given room on the right of the text, inside the
// border (for buttons drawn over it).
func (t *Theme) field(gtx C, ed *widget.Editor, hint string, right unit.Dp) (d D) {
	defer notAllowed(gtx, &d)
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	border := colBorderHi
	if gtx.Focused(ed) {
		border = colAccent
	}
	return surface(gtx, colSurface, border, 7, layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: right}, func(gtx C) D {
		e := material.Editor(t.Theme, ed, hint)
		e.TextSize = 13.5
		e.HintColor = colFaint
		if !gtx.Enabled() {
			e.Color = colFaint
		}
		e.SelectionColor = colAccentSoft
		return e.Layout(gtx)
	})
}

// ---- Status pill --------------------------------------------------------

func (t *Theme) Status(gtx C, ok bool, label string) D {
	c := colSuccess
	if !ok {
		c = colWarn
	}
	return row(gtx,
		layout.Rigid(func(gtx C) D { return dot(gtx, c, 8) }),
		hgap(8),
		layout.Rigid(func(gtx C) D {
			l := t.Text(14, colText, label)
			l.Font.Weight = font.Medium
			return l.Layout(gtx)
		}),
	)
}

// Divider draws a hairline.
func Divider(gtx C) D {
	h := gtx.Dp(unit.Dp(1))
	sz := image.Pt(gtx.Constraints.Max.X, h)
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, colBorder)
	return D{Size: sz}
}
