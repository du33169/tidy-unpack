package ui

import (
	"image"
	"image/color"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
)

// dropdown is a combo box: a button showing the selected option that opens
// the list of options right below it. The list is drawn over the page with
// op.Defer, so it takes no room in the layout and is not clipped by the
// scrolling list or the card around the button.
//
// Like widget.Enum, Value is the selected key and Update reports a change.
// Update must run before Layout in a frame (Layout handles the clicks too,
// keeping a change for the next Update).
type dropdown struct {
	Value string

	open    bool
	changed bool
	btn     widget.Clickable
	items   []widget.Clickable
	keys    []string // the option keys of the last Layout
	scrim   bool     // tag: presses outside the list close it
	panel   bool     // tag: presses on the list's padding do nothing

	// where the button is in the window, found when the list opens (see popupRoom)
	placed   bool
	originOK bool
	origin   image.Point
}

// popupRoom tells a dropdown where its button is in the window, so that the
// list can open upwards when there is no room below. Gio gives pointer
// positions only in local coordinates and has no way to read the current
// transformation, so the window records each press in window coordinates:
// the button's origin is that position minus the position of the same press
// on the button (its Clickable's history; same frame time). A list opened
// with the keyboard opens downwards.
type popupRoom struct {
	tag   bool
	known bool // a window is tracking presses (not so in tests)
	win   image.Point
	press image.Point
	at    time.Time
}

// begin reads the presses of the last frame; call before the window content.
func (r *popupRoom) begin(gtx C) {
	r.known = true
	r.win = gtx.Constraints.Max
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &r.tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			r.press, r.at = e.Position.Round(), gtx.Now
		}
	}
}

// end registers the window area over the content, passing the presses on.
func (r *popupRoom) end(gtx C) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &r.tag)
}

// place finds the button's origin when the list has just opened with a click.
func (d *dropdown) place(gtx C, r *popupRoom) {
	if !d.open {
		d.placed = false
		return
	}
	if d.placed {
		return
	}
	d.placed, d.originOK = true, false
	if h := d.btn.History(); r.known && len(h) > 0 {
		p := h[len(h)-1]
		// the press that opened the list, not an old one before a keyboard open
		if p.Start.Equal(r.at) && gtx.Now.Sub(p.Start) < time.Second {
			d.origin, d.originOK = r.press.Sub(p.Position), true
		}
	}
}

// Update reports whether the user picked another option since the last call.
func (d *dropdown) Update(gtx C) bool {
	d.update(gtx)
	ch := d.changed
	d.changed = false
	return ch
}

func (d *dropdown) update(gtx C) {
	if d.btn.Clicked(gtx) {
		d.open = !d.open
	}
	for i := range d.items {
		if d.items[i].Clicked(gtx) && i < len(d.keys) {
			if d.keys[i] != d.Value {
				d.Value = d.keys[i]
				d.changed = true
			}
			d.open = false
		}
	}
	// the scrim also takes the wheel, so the page does not scroll away from an open list
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.scrim, Kinds: pointer.Press | pointer.Scroll,
			ScrollX: pointer.ScrollRange{Min: -1 << 30, Max: 1 << 30},
			ScrollY: pointer.ScrollRange{Min: -1 << 30, Max: 1 << 30}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Press {
			d.open = false
		}
	}
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: &d.panel, Kinds: pointer.Press}); !ok {
			break
		}
	}
	if d.open {
		for {
			if _, ok := gtx.Event(key.Filter{Name: key.NameEscape}); !ok {
				break
			}
			d.open = false
		}
	}
}

// Dropdown lays out the button; when open, the list is drawn later, on top.
func (t *Theme) Dropdown(gtx C, d *dropdown, opts []segment) D {
	d.update(gtx)
	if !gtx.Enabled() { // e.g. a dialog is shown
		d.open = false
	}
	d.place(gtx, &t.room)
	if len(d.items) < len(opts) {
		d.items = append(d.items, make([]widget.Clickable, len(opts)-len(d.items))...)
	}
	d.keys = d.keys[:0]
	label := ""
	for _, o := range opts {
		d.keys = append(d.keys, o.Key)
		if o.Key == d.Value {
			label = o.Label
		}
	}

	// the button is as wide as the widest option, so it does not change
	// width with the selection
	lw := 0
	for _, o := range opts {
		lw = max(lw, t.measure(gtx, t.Text(13, colText, o.Label)).X)
	}
	enabled := gtx.Enabled()
	gtx.Constraints.Min = image.Point{}
	bd := d.btn.Layout(gtx, func(gtx C) D {
		if enabled {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		border := colBorder
		if enabled && (d.btn.Hovered() || d.open) {
			border = colBorderHi
		}
		fg, chev := colText, colMuted
		if !enabled {
			fg, chev = colFaint, colFaint
		}
		return surface(gtx, colSurface, border, 8, layout.Inset{Top: 5, Bottom: 5, Left: 12, Right: 8}, func(gtx C) D {
			return row(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = lw
					return t.Text(13, fg, label).Layout(gtx)
				}),
				hgap(6),
				layout.Rigid(func(gtx C) D { return icon(gtx, icChevD, chev, 16) }),
			)
		})
	})

	notAllowed(gtx, &bd)
	if d.open {
		m := op.Record(gtx.Ops)
		t.dropdownList(gtx, d, opts, bd.Size)
		op.Defer(gtx.Ops, m.Stop())
	}
	return bd
}

// dropdownList draws the open list below a button of the given size (above
// it when only there it fits), over a scrim that covers the whole window. It
// runs deferred: the transformation is the button's, the clip is reset.
func (t *Theme) dropdownList(gtx C, d *dropdown, opts []segment, btn image.Point) {
	const far = 1 << 24
	sc := clip.Rect{Min: image.Pt(-far, -far), Max: image.Pt(far, far)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &d.scrim)
	sc.Pop()

	gtx.Constraints = layout.Constraints{Min: image.Pt(btn.X, 0), Max: image.Pt(far, far)}
	m := op.Record(gtx.Ops)
	pd := surface(gtx, colSurface, colBorderHi, 8, layout.UniformInset(4), func(gtx C) D {
		children := make([]layout.FlexChild, len(opts))
		for i, o := range opts {
			children[i] = layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				clk := &d.items[i]
				return clk.Layout(gtx, func(gtx C) D {
					pointer.CursorPointer.Add(gtx.Ops)
					sel := o.Key == d.Value
					bg := colSurface
					if clk.Hovered() {
						bg = colHover
					}
					return surface(gtx, bg, color.NRGBA{}, 6, layout.Inset{Top: 5, Bottom: 5, Left: 6, Right: 12}, func(gtx C) D {
						return row(gtx,
							layout.Rigid(func(gtx C) D {
								if sel {
									return icon(gtx, icCheck, colAccent, 16)
								}
								return layout.Spacer{Width: 16, Height: 16}.Layout(gtx)
							}),
							hgap(6),
							layout.Rigid(func(gtx C) D {
								l := t.Text(13, colText, o.Label)
								if sel {
									l.Font.Weight = font.Medium
								}
								return l.Layout(gtx)
							}),
						)
					})
				})
			})
		}
		// the items fill the width of the widest one (or of the button)
		gtx.Constraints.Max.X = gtx.Constraints.Min.X
		for _, o := range opts {
			w := t.measure(gtx, t.Text(13, colText, o.Label)).X + gtx.Dp(6+16+6+12)
			gtx.Constraints.Max.X = max(gtx.Constraints.Max.X, w)
		}
		return col(gtx, children...)
	})
	call := m.Stop()

	// right edges aligned (the rows put their controls on the right)
	gap := gtx.Dp(4)
	x, y := btn.X-pd.Size.X, btn.Y+gap
	if d.originOK {
		margin := gtx.Dp(8)
		below := t.room.win.Y - margin - (d.origin.Y + btn.Y + gap)
		above := d.origin.Y - gap - margin
		if pd.Size.Y > below && above > below {
			y = -gap - pd.Size.Y
		}
	}
	defer offset(gtx, x, y).Pop()
	pc := clip.Rect{Max: pd.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &d.panel)
	pc.Pop()
	call.Add(gtx.Ops)
}

// measure returns the size of a label laid out without constraints; nothing is drawn.
func (t *Theme) measure(gtx C, l interface{ Layout(C) D }) image.Point {
	gtx.Constraints = layout.Constraints{Max: image.Pt(1<<24, 1<<24)}
	m := op.Record(gtx.Ops)
	d := l.Layout(gtx)
	m.Stop()
	return d.Size
}

// DropdownRow is SegmentedRow with a dropdown as the control.
func (t *Theme) DropdownRow(gtx C, title layout.Widget, d *dropdown, opts []segment, desc string) D {
	return t.controlRow(gtx, title, func(gtx C) D { return t.Dropdown(gtx, d, opts) }, desc)
}
