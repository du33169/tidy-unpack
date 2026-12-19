package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"tidyunpack/internal/engine"
)

// A click anywhere on a folder row opens or closes it; a click on the
// checkbox only toggles the checkbox.
func TestTreeRowClick(t *testing.T) {
	th := NewTheme()
	sub := &engine.Node{Name: "sub", Dir: true, Children: []*engine.Node{{Name: "f.txt"}}}
	root := &engine.Node{Name: "root", Dir: true, Children: []*engine.Node{sub}}
	tv := newTreeView()
	tv.checks = true
	tv.expand(root)
	var check widget.Bool
	deco := func(n *engine.Node) rowDeco {
		if n == root {
			return rowDeco{check: &check}
		}
		return rowDeco{}
	}
	metric := unit.Metric{PxPerDp: 1, PxPerSp: 1}
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: metric,
			Constraints: layout.Exact(image.Pt(400, 300)), Now: time.Now()}
		tv.Layout(gtx, th, root, deco)
		r.Frame(&ops)
	}
	var mops op.Ops
	rowH := tv.row(layout.Context{Ops: &mops, Metric: metric, Constraints: layout.Constraints{Max: image.Pt(400, 300)}},
		th, treeRow{n: root}, deco(root)).Size.Y
	click := func(x, y int) {
		pos := f32.Pt(float32(x), float32(y))
		r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos})
		frame()
		r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos})
		frame()
		frame()
	}
	frame()
	click(200, rowH+rowH/2) // on the label of "sub"
	if !tv.open[sub] {
		t.Fatal("a click on a folder row does not open it")
	}
	click(200, rowH+rowH/2)
	if tv.open[sub] {
		t.Fatal("a second click does not close it")
	}
	click(padDp+8, rowH/2) // on the checkbox of "root"
	if !check.Value || !tv.open[root] {
		t.Fatalf("checkbox click: checked=%v, root open=%v; want true, true", check.Value, tv.open[root])
	}
}
