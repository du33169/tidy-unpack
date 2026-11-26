package ui

import (
	"image"
	"image/color"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// passwordInput is a password field with a password book button and a "save
// to the password book" checkbox. It is shared by the password dialog and the
// planner rows, which arrange its parts.
//
// The button opens a drop-down list of the passwords (choices); while the book
// is being tried it spins, and once all of it was tried in vain its key turns
// grey and the list says so.
type passwordInput struct {
	ed      widget.Editor
	choices []string // saved passwords to pick from; none = no drop-down list
	trying  bool     // the password book is being tried
	tried   bool     // the password book was tried, none of it works
	open    bool     // the list is shown
	toggle  widget.Clickable
	picks   []widget.Clickable
	list    widget.List
	save    widget.Bool // save the password to the password book once it works
}

func (in *passwordInput) init() {
	in.ed.SingleLine = true
	in.ed.Submit = true
	in.ed.Mask = '•'
	in.list.Axis = layout.Vertical
}

// setChoices sets the passwords of the drop-down list.
func (in *passwordInput) setChoices(choices []string) {
	in.choices = choices
	if len(in.picks) != len(choices) {
		in.picks = make([]widget.Clickable, len(choices))
	}
	if len(choices) == 0 {
		in.open = false
	}
}

func (in *passwordInput) text() string { return in.ed.Text() }

// update handles the input: submit is Enter in the field, changed is any edit,
// picking a password from the list included (it is filled in, not confirmed).
func (in *passwordInput) update(gtx C) (submit, changed bool) {
	for {
		ev, ok := in.ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			submit = true
		case widget.ChangeEvent:
			changed = true
		}
	}
	if in.toggle.Clicked(gtx) {
		in.open = !in.open
	}
	for i := range in.picks {
		if in.picks[i].Clicked(gtx) {
			in.ed.SetText(in.choices[i])
			n := in.ed.Len()
			in.ed.SetCaret(n, n)
			in.open = false
			gtx.Execute(key.FocusCmd{Tag: &in.ed})
			changed = true
		}
	}
	return submit, changed
}

// focus gives the field the keyboard focus.
func (in *passwordInput) focus(gtx C) { gtx.Execute(key.FocusCmd{Tag: &in.ed}) }

// layoutField draws the field and, when the password book has passwords or
// is being tried, its button.
func (in *passwordInput) layoutField(gtx C, th *Theme, hint string) D {
	if len(in.choices) == 0 && !in.trying {
		return th.Field(gtx, &in.ed, hint)
	}
	return row(gtx,
		layout.Flexed(1, func(gtx C) D { return th.Field(gtx, &in.ed, hint) }),
		hgap(4),
		layout.Rigid(func(gtx C) D { return in.layoutButton(gtx, th) }),
	)
}

// layoutButton is the password book button: a spinner while the book is
// tried, else the toggle of the list.
func (in *passwordInput) layoutButton(gtx C, th *Theme) D {
	gtx.Constraints.Min = image.Point{}
	if in.trying {
		return layout.UniformInset(8).Layout(gtx, func(gtx C) D { return spinner(gtx, th, 16, colMuted) })
	}
	return in.layoutToggle(gtx)
}

// bookIcon is a book with a key at its lower right: blue while its
// passwords are still to be tried, grey once they all were (nothing went
// wrong: the user only has to type the password).
func (in *passwordInput) bookIcon(gtx C, bg color.NRGBA) D {
	book, key := colMuted, colAccent
	if in.open {
		book = colAccent
	}
	if in.tried {
		key = colFaint
	}
	sz, ks := gtx.Dp(22), gtx.Dp(13)
	icon(gtx, icBook, book, 20)
	// the key overlaps the book's lower right corner, set in a plate of the
	// background so it stays apart in any color. The key glyph spans y 6–18
	// of its 24 units; the plate hugs it with a 1dp margin.
	defer op.Offset(image.Pt(sz-ks, sz-ks)).Push(gtx.Ops).Pop()
	u := func(v float32) int { return int(v*float32(ks)/24 + 0.5) }
	m := gtx.Dp(1)
	func() {
		defer op.Offset(image.Pt(-m, u(6)-m)).Push(gtx.Ops).Pop()
		h := u(18) - u(6) + 2*m
		fillRRect(gtx, image.Pt(ks+2*m, h), h/2, bg)
	}()
	icon(gtx, icKey, key, 13)
	return D{Size: image.Pt(sz, sz)}
}

// layoutToggle is the button of the list; it stays highlighted while the
// list is open.
func (in *passwordInput) layoutToggle(gtx C) D {
	gtx.Constraints.Min = image.Point{}
	clk := &in.toggle
	bg, fill := colSurface, false // the field rows sit on the surface
	switch {
	case in.open:
		bg, fill = colAccentSoft, true
	case clk.Hovered():
		bg, fill = colRail, true
	}
	return clk.Layout(gtx, func(gtx C) D {
		return layout.Background{}.Layout(gtx,
			func(gtx C) D {
				sz := gtx.Constraints.Min
				if fill {
					fillRRect(gtx, sz, gtx.Dp(6), bg)
				}
				pointer.CursorPointer.Add(gtx.Ops)
				return D{Size: sz}
			},
			func(gtx C) D {
				return layout.UniformInset(5).Layout(gtx, func(gtx C) D { return in.bookIcon(gtx, bg) })
			})
	})
}

// layoutList draws the opened drop-down list, at most maxH high. It is part
// of the layout rather than an overlay, so it cannot be cut off by a small
// window. It looks like a menu: grey panel, rows with a key icon. When the
// passwords were all tried automatically a small note at the top says so.
func (in *passwordInput) layoutList(gtx C, th *Theme, maxH int) D {
	if !in.open || len(in.choices) == 0 {
		return D{}
	}
	return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.Y = maxH
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		return surface(gtx, colRail, colRail, 8, layout.UniformInset(4), func(gtx C) D {
			return col(gtx,
				layout.Rigid(func(gtx C) D {
					if !in.tried {
						return D{}
					}
					return layout.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}.Layout(gtx,
						th.Text(12, colFaint, T("All of these were tried automatically")).Layout)
				}),
				// the rest of the height; the list scrolls
				layout.Rigid(func(gtx C) D { return in.layoutChoices(gtx, th) }),
			)
		})
	})
}

// layoutChoices is the scrolling list of passwords.
func (in *passwordInput) layoutChoices(gtx C, th *Theme) D {
	return th.list(gtx, &in.list, len(in.choices), func(gtx C, i int) D {
		clk := &in.picks[i]
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return clk.Layout(gtx, func(gtx C) D {
			bg, fg := color.NRGBA{}, colText
			if clk.Hovered() || gtx.Focused(clk) {
				bg, fg = colSurface, colAccent
			}
			return surface(gtx, bg, bg, 6, layout.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}, func(gtx C) D {
				pointer.CursorPointer.Add(gtx.Ops)
				return row(gtx,
					layout.Rigid(func(gtx C) D { return icon(gtx, icKey, colFaint, 14) }),
					hgap(8),
					layout.Flexed(1, func(gtx C) D {
						l := th.Text(13, fg, in.choices[i])
						l.MaxLines = 1
						l.Truncator = "…"
						return l.Layout(gtx)
					}),
				)
			})
		})
	})
}

// layoutSave draws the "save to the password book" checkbox.
func (in *passwordInput) layoutSave(gtx C, th *Theme, label string) D {
	return th.Checkbox(gtx, &in.save, label)
}

// spinner is an indeterminate progress indicator of the given size.
func spinner(gtx C, th *Theme, size unit.Dp, c color.NRGBA) D {
	s := gtx.Dp(size)
	gtx.Constraints = layout.Exact(image.Pt(s, s))
	l := material.Loader(th.Theme)
	l.Color = c
	return l.Layout(gtx)
}
