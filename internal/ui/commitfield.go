package ui

import (
	"image"
	"image/color"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
)

// commitField is a settings text field whose text is applied only when
// committed: with its check button, Enter (single-line fields) or when it
// loses the focus (a press elsewhere on the page, see settings.Layout); the
// settings also commit
// it when the page is left or the window closes. Until then the setting
// keeps its value; the cross button puts it back in the field.
type commitField struct {
	ed         widget.Editor
	ok, cancel widget.Clickable
	synced     string // the setting's value the text was last set from
	focused    bool
	area       bool // the target of the presses on the field and its buttons
	pressed    bool // the field or its buttons were pressed in this frame
}

func newCommitField(singleLine bool) commitField {
	return commitField{ed: widget.Editor{SingleLine: singleLine, Submit: singleLine}}
}

// set shows value, the setting's current value, in the field.
func (f *commitField) set(value string) {
	f.ed.SetText(value)
	f.synced = value
}

// dirty reports whether the text differs from the setting.
func (f *commitField) dirty() bool { return f.ed.Text() != f.synced }

// revert shows the setting's value again (the cross button, or a committed
// text was rejected).
func (f *commitField) revert() { f.ed.SetText(f.synced) }

// update handles the field's input; value is the setting's current value,
// shown when it was changed elsewhere (another field, "Detect", a password
// saved after an extraction). It reports whether a changed text was
// committed: the caller applies it.
func (f *commitField) update(gtx C, value string) (commit bool) {
	if value != f.synced {
		f.set(value)
	}
	for {
		ev, ok := f.ed.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			commit = true
		}
	}
	if f.ok.Clicked(gtx) {
		commit = true
	}
	if f.cancel.Clicked(gtx) {
		f.revert()
	}
	f.pressed = false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &f.area, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Press {
			f.pressed = true
		}
	}
	focused := gtx.Focused(&f.ed)
	if f.focused && !focused {
		commit = true
	}
	f.focused = focused
	return commit && f.dirty()
}

// commitIconSize is the size of the button icons; with their inset of 4 on
// each side a button is commitIconSize+8 square.
const commitIconSize = 18

// commitButtonsWidth is the width of the check and cross buttons with the
// margin on their right, in dp: the room they take in the field.
const commitButtonsWidth = 2*(commitIconSize+8) + 4

// CommitField draws the field with its check and cross buttons inside it, on
// the right, shown only while the field is being edited and its text is not
// applied yet; the text makes room for them meanwhile. The field keeps its
// size.
func (t *Theme) CommitField(gtx C, f *commitField, hint string) D {
	shown := gtx.Enabled() && gtx.Focused(&f.ed) && f.dirty()
	button := func(clk *widget.Clickable, ic *widget.Icon, col color.NRGBA, label string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min = image.Point{}
			return clk.Layout(gtx, func(gtx C) D {
				semantic.LabelOp(label).Add(gtx.Ops)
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
						return layout.UniformInset(4).Layout(gtx, func(gtx C) D { return icon(gtx, ic, col, commitIconSize) })
					})
			})
		})
	}
	right, at, inset := unit.Dp(10), layout.E, layout.Inset{Right: 4}
	if shown {
		right = commitButtonsWidth + 2
	}
	if !f.ed.SingleLine { // in the bottom corner of a text area
		at, inset.Bottom = layout.SE, 4
	}
	minSize := gtx.Constraints.Min // e.g. the height of a text area
	dims := layout.Stack{Alignment: at}.Layout(gtx,
		layout.Stacked(func(gtx C) D {
			gtx.Constraints.Min = minSize // Stack lifts it
			return t.field(gtx, &f.ed, hint, right)
		}),
		layout.Stacked(func(gtx C) D {
			if !shown {
				return D{}
			}
			return inset.Layout(gtx, func(gtx C) D {
				return row(gtx,
					button(&f.ok, icCheck, colAccent, T("Apply")),
					button(&f.cancel, icClose, colMuted, T("Undo the change")),
				)
			})
		}),
	)
	// a press here does not leave the field (see settings.Layout); the
	// field and its buttons still get it
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &f.area)
	return dims
}
