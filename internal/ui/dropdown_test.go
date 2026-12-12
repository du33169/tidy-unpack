package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"tidyunpack/internal/config"
)

// The dropdown opens over the page without moving it, picks an option, and
// closes on a press outside (which does not reach the widget below) or Escape.
func TestDropdown(t *testing.T) {
	th := NewTheme()
	d := &dropdown{Value: "system"}
	opts := []segment{{"system", "System"}, {"en", "English"}, {"zh", "简体中文"}}
	var below widget.Clickable
	var r input.Router
	var ops op.Ops
	var btn, belowDims D
	changes, belowClicks := 0, 0
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(400, 400)), Now: time.Now()}
		if d.Update(gtx) {
			changes++
		}
		if below.Clicked(gtx) {
			belowClicks++
		}
		st := offset(gtx, 20, 20)
		btn = th.Dropdown(gtx, d, opts)
		st.Pop()
		st = offset(gtx, 0, 20+btn.Size.Y)
		belowDims = below.Layout(gtx, func(gtx C) D { return D{Size: image.Pt(400, 200)} })
		st.Pop()
		r.Frame(&ops)
	}
	click := func(x, y int) {
		pos := f32.Pt(float32(x), float32(y))
		r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos})
		frame()
		r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos})
		frame()
		frame()
	}
	frame()
	closed := btn.Size
	bx, by := 20+btn.Size.X/2, 20+btn.Size.Y/2
	// an item is as high as the button: both are a 16dp icon or a line of 13sp text, 5dp above and below
	item := func(i int) (int, int) { return bx, 20 + btn.Size.Y + 4 + 4 + i*btn.Size.Y + btn.Size.Y/2 }

	click(bx, by)
	if !d.open {
		t.Fatal("not open after a click on the button")
	}
	if btn.Size != closed || belowDims.Size.Y != 200 {
		t.Errorf("layout changed when open: button %v, was %v", btn.Size, closed)
	}

	click(item(2))
	if d.open || d.Value != "zh" || changes != 1 {
		t.Errorf("after picking the 3rd option: open %v, value %q, changes %d", d.open, d.Value, changes)
	}
	if belowClicks != 0 {
		t.Error("the click on the list reached the widget below")
	}

	click(bx, by)
	click(item(2)) // the selected option again: no change
	if d.open || changes != 1 {
		t.Errorf("picking the selected option: open %v, changes %d", d.open, changes)
	}

	click(bx, by)
	click(380, 200) // outside the list, over the widget below
	if d.open || belowClicks != 0 || d.Value != "zh" {
		t.Errorf("press outside: open %v, clicks below %d, value %q", d.open, belowClicks, d.Value)
	}
	click(380, 200) // closed: the widget below gets it
	if belowClicks != 1 {
		t.Errorf("clicks below %d, want 1", belowClicks)
	}

	click(bx, by)
	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	frame()
	if d.open {
		t.Error("still open after Escape")
	}
}

// Near the bottom of the window, a list opened with a click opens upwards.
func TestDropdownOpensUp(t *testing.T) {
	th := NewTheme()
	d := &dropdown{Value: "a"}
	opts := []segment{{"a", "Alpha"}, {"b", "Beta"}, {"c", "Gamma"}}
	var r input.Router
	var ops op.Ops
	var btn D
	top := 360 // the button's y
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(400, 400)), Now: time.Now()}
		th.room.begin(gtx)
		d.Update(gtx)
		st := offset(gtx, 20, top)
		btn = th.Dropdown(gtx, d, opts)
		st.Pop()
		th.room.end(gtx)
		r.Frame(&ops)
	}
	click := func(x, y int) {
		pos := f32.Pt(float32(x), float32(y))
		r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos})
		frame()
		r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos})
		frame()
		frame()
	}
	frame()
	bx := 20 + btn.Size.X/2
	click(bx, top+btn.Size.Y/2)
	if !d.open || !d.originOK || d.origin != image.Pt(20, top) {
		t.Fatalf("open %v, origin %v (known %v), want (20,%d)", d.open, d.origin, d.originOK, top)
	}
	// the list ends 4dp above the button; its last item is 4dp above that
	click(bx, top-4-4-btn.Size.Y/2)
	if d.Value != "c" || d.open {
		t.Errorf("value %q, open %v; want c, closed", d.Value, d.open)
	}
}

func TestShotDropdown(t *testing.T) {
	dir := os.Getenv("TIDY_SHOT")
	if dir == "" {
		t.Skip("set TIDY_SHOT to a directory")
	}
	th := NewTheme()
	defer th.setDark(false)
	cases := []struct {
		name string
		size image.Point
		prep func(s *settings)
		card func(s *settings) layout.Widget
	}{
		{"lang", image.Pt(640, 260),
			func(s *settings) { s.lang.Value, s.lang.open = "zh", true },
			func(s *settings) layout.Widget { return func(gtx C) D { return s.interfaceCard(gtx, th) } }},
		{"rules", image.Pt(640, 720),
			func(s *settings) { s.rule.Value, s.shapes[1].open = string(config.RulePerType), true },
			func(s *settings) layout.Widget { return func(gtx C) D { return s.extractionCard(gtx, th) } }},
		{"rules-auto", image.Pt(640, 720),
			func(s *settings) { s.rule.Value = string(config.RuleDefault) },
			func(s *settings) layout.Widget { return func(gtx C) D { return s.extractionCard(gtx, th) } }},
	}
	for _, c := range cases {
		for _, dark := range []bool{false, true} {
			th.setDark(dark)
			s, _ := testSettings(t)
			c.prep(s)
			win, err := headless.NewWindow(c.size.X, c.size.Y)
			if err != nil {
				t.Skip(err)
			}
			var ops op.Ops
			var r input.Router
			gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(c.size), Now: time.Now()}
			paintBg(gtx)
			gtx.Constraints.Min = image.Point{}
			layout.UniformInset(16).Layout(gtx, c.card(s))
			if err := win.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			img := image.NewRGBA(image.Rectangle{Max: c.size})
			if err := win.Screenshot(img); err != nil {
				t.Fatal(err)
			}
			name := "dropdown-" + c.name + "-light.png"
			if dark {
				name = "dropdown-" + c.name + "-dark.png"
			}
			f, _ := os.Create(filepath.Join(dir, name))
			png.Encode(f, img)
			f.Close()
			win.Release()
		}
	}
}

// A disabled control shows the "not allowed" cursor, except under a dialog,
// whose scrim covers the disabled page.
func TestNotAllowedCursor(t *testing.T) {
	th := NewTheme()
	d := &dropdown{Value: "a"}
	opts := []segment{{"a", "Alpha"}, {"b", "Beta"}}
	var r input.Router
	var ops op.Ops
	host := &modalHost{inv: func() {}}
	disabled := false
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(400, 400)), Now: time.Now()}
		host.Layout(gtx, th, func(gtx C) D {
			if disabled {
				gtx = gtx.Disabled()
			}
			st := offset(gtx, 20, 20)
			th.Dropdown(gtx, d, opts)
			st.Pop()
			return D{Size: gtx.Constraints.Max}
		})
		r.Frame(&ops)
	}
	hover := func() pointer.Cursor {
		frame()
		r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(30, 30)})
		frame()
		return r.Cursor()
	}
	if c := hover(); c != pointer.CursorPointer {
		t.Errorf("enabled: cursor %v, want pointer", c)
	}
	disabled = true
	if c := hover(); c != pointer.CursorNotAllowed {
		t.Errorf("disabled: cursor %v, want not allowed", c)
	}
	disabled = false
	host.showLicense("t", "", "none") // a dialog disables the page
	if c := hover(); c != pointer.CursorDefault {
		t.Errorf("under a dialog: cursor %v, want default", c)
	}
}
