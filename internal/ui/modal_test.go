package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// driver drives dialogs through Gio's input router (no real input).
type driver struct {
	r   input.Router
	ops op.Ops
	th  *Theme
	h   *modalHost
}

func (s *driver) frame() {
	s.ops.Reset()
	gtx := layout.Context{
		Ops:         &s.ops,
		Source:      s.r.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(600, 460)),
		Now:         time.Now(),
	}
	s.h.Layout(gtx, s.th, func(gtx C) D { return D{Size: gtx.Constraints.Max} })
	s.r.Frame(&s.ops)
}

func TestPasswordRetryDialog(t *testing.T) {
	s := &driver{th: NewTheme()}
	s.h = &modalHost{inv: func() {}}
	type reply struct {
		pw string
		ok bool
	}
	got := make(chan reply, 2)
	go func() {
		pw, ok := s.h.Password("enc", false)
		got <- reply{pw, ok}
		pw, ok = s.h.Password("enc", true) // the engine asks again: wrong password
		got <- reply{pw, ok}
	}()
	wait := func() (reply, bool) {
		for i := 0; i < 50; i++ {
			s.frame()
			select {
			case r := <-got:
				return r, true
			default:
				time.Sleep(10 * time.Millisecond)
			}
		}
		return reply{}, false
	}
	for s.h.top() == nil {
		time.Sleep(time.Millisecond)
	}
	s.frame() // focus the field
	s.r.Queue(key.EditEvent{Text: "wrong"})
	s.r.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	s.r.Queue(key.Event{Name: key.NameReturn, State: key.Release})
	r, ok := wait()
	if !ok || !r.ok || r.pw != "wrong" {
		t.Fatalf("first answer %+v (answered %v)", r, ok)
	}
	// the retry dialog must stay open until the user answers
	if r, ok := wait(); ok {
		t.Fatalf("retry dialog closed by itself: %+v", r)
	}
}

// TestShotPasswordDialog renders the password page offscreen to PNG files
// when TIDY_SHOT names a directory (visual check, no real input involved).
func TestShotPasswordDialog(t *testing.T) {
	dir := os.Getenv("TIDY_SHOT")
	if dir == "" {
		t.Skip("set TIDY_SHOT to a directory")
	}
	th := NewTheme()
	for _, retry := range []bool{false, true} {
		h := &modalHost{inv: func() {}}
		m := &passwordModal{name: "enc", retry: retry}
		m.answer.init()
		m.ed.SingleLine, m.ed.Mask = true, '•'
		h.queue = append(h.queue, m)
		sz := image.Pt(584, 421) // client area of the 600x460 task window
		win, err := headless.NewWindow(sz.X, sz.Y)
		if err != nil {
			t.Skip(err)
		}
		var ops op.Ops
		var r input.Router
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(sz), Now: time.Now()}
		paintBg(gtx)
		h.Layout(gtx, th, func(gtx C) D { return D{} })
		if err := win.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: sz})
		if err := win.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		f, _ := os.Create(filepath.Join(dir, fmt.Sprintf("pw-retry-%v.png", retry)))
		png.Encode(f, img)
		f.Close()
		win.Release()
	}
}
