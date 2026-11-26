package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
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

	"tidyunpack/internal/engine"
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
		pw   string
		save bool
		ok   bool
	}
	got := make(chan reply, 2)
	go func() {
		pw, save, ok := s.h.Password(engine.PasswordRequest{ArchiveName: "enc"})
		got <- reply{pw, save, ok}
		// the engine asks again: wrong password
		pw, save, ok = s.h.Password(engine.PasswordRequest{ArchiveName: "enc", Retry: true})
		got <- reply{pw, save, ok}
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
	if !ok || !r.ok || r.pw != "wrong" || r.save {
		t.Fatalf("first answer %+v (answered %v)", r, ok)
	}
	// the retry dialog must stay open until the user answers
	if r, ok := wait(); ok {
		t.Fatalf("retry dialog closed by itself: %+v", r)
	}
}

// The drop-down list opens, fills in a password without confirming it, and
// closes; Enter then confirms. Without choices there is no list.
func TestPasswordChoices(t *testing.T) {
	s := &driver{th: NewTheme()}
	s.h = &modalHost{inv: func() {}}
	m := newPasswordModal(engine.PasswordRequest{ArchiveName: "enc", Choices: []string{"first", "第二个", "third"}})
	s.h.queue = append(s.h.queue, m)
	click := func(p image.Point) {
		pos := f32.Pt(float32(p.X), float32(p.Y))
		s.r.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos},
		)
		s.frame()
		s.frame()
	}
	// a point on the text (the bounds of a label are taller than its text)
	find := func(label string) (image.Point, bool) {
		for _, n := range s.r.AppendSemantics(nil) {
			if n.Desc.Label == label {
				return n.Desc.Bounds.Min.Add(image.Pt(5, 5)), true
			}
		}
		return image.Point{}, false
	}
	s.frame()
	s.frame()
	if _, ok := find("first"); ok {
		t.Fatal("list is open at first")
	}

	m.in.toggle.Click()
	s.frame()
	s.frame()
	p, ok := find("第二个")
	if !ok {
		t.Fatal("list does not open")
	}
	click(p)
	if got := m.in.text(); got != "第二个" || m.in.open {
		t.Fatalf("field %q, list open %v", got, m.in.open)
	}
	if s.h.top() == nil {
		t.Fatal("picking confirmed the dialog")
	}

	s.r.Queue(key.EditEvent{Range: key.Range{Start: 3, End: 3}, Text: "!"}) // the field has the focus
	s.frame()
	s.r.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	s.frame()
	s.frame()
	if got := m.in.text(); got != "第二个!" {
		t.Errorf("field %q", got)
	}
	if s.h.top() != nil {
		t.Error("Enter does not confirm")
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
	var long []string
	for i := range 30 {
		long = append(long, fmt.Sprintf("password-%d %s", i, strings.Repeat("x", 4*i)))
	}
	for _, c := range []struct {
		name    string
		retry   bool
		choices []string
		open    bool
	}{
		{"plain", false, nil, false}, {"retry", true, nil, false}, {"tried", false, []string{"abc", "密码123"}, true},
		{"closed", false, long, false}, {"few", true, []string{"abc", "密码123"}, true}, {"long", true, long, true},
	} {
		h := &modalHost{inv: func() {}}
		m := newPasswordModal(engine.PasswordRequest{ArchiveName: "enc", Retry: c.retry, Choices: c.choices,
			BookTried: c.name == "tried", CanSave: c.name != "plain", Save: c.retry})
		m.in.open = c.open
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
		f, _ := os.Create(filepath.Join(dir, "pw-"+c.name+".png"))
		png.Encode(f, img)
		f.Close()
		win.Release()
	}
}
