package ui

import (
	"image"
	"image/color"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// passwordInput is a password field with an optional drop-down list of the
// password book and a "save to the password book" checkbox. It is shared by
// the password dialog and the planner rows, which arrange its parts.
type passwordInput struct {
	ed      widget.Editor
	choices []string // saved passwords to pick from; none = no drop-down list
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

// layoutField draws the field and, with choices, the password book button.
func (in *passwordInput) layoutField(gtx C, th *Theme, hint string) D {
	if len(in.choices) == 0 {
		return th.Field(gtx, &in.ed, hint)
	}
	return row(gtx,
		layout.Flexed(1, func(gtx C) D { return th.Field(gtx, &in.ed, hint) }),
		hgap(4),
		layout.Rigid(func(gtx C) D { return in.layoutToggle(gtx) }),
	)
}

// layoutToggle is the password book button; it stays highlighted while the
// list is open.
func (in *passwordInput) layoutToggle(gtx C) D {
	gtx.Constraints.Min = image.Point{}
	clk := &in.toggle
	return clk.Layout(gtx, func(gtx C) D {
		return layout.Background{}.Layout(gtx,
			func(gtx C) D {
				sz := gtx.Constraints.Min
				switch {
				case in.open:
					fillRRect(gtx, sz, gtx.Dp(6), colAccentSoft)
				case clk.Hovered():
					fillRRect(gtx, sz, gtx.Dp(6), colRail)
				}
				pointer.CursorPointer.Add(gtx.Ops)
				return D{Size: sz}
			},
			func(gtx C) D {
				c := colMuted
				if in.open {
					c = colAccent
				}
				return layout.UniformInset(6).Layout(gtx, func(gtx C) D { return icon(gtx, icBook, c, 20) })
			})
	})
}

// layoutList draws the opened drop-down list, at most maxH high. It is part
// of the layout rather than an overlay, so it cannot be cut off by a small
// window. It looks like a menu: grey panel, rows with a key icon.
func (in *passwordInput) layoutList(gtx C, th *Theme, maxH int) D {
	if !in.open || len(in.choices) == 0 {
		return D{}
	}
	return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.Y = maxH
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		return surface(gtx, colRail, colRail, 8, layout.UniformInset(4), func(gtx C) D {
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
