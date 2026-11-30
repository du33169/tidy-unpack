package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
)

func testSettings(t *testing.T, passwords ...string) (*settings, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), config.FileName)
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PasswordBook.Passwords = passwords
	return newSettings(&state{cfg: cfg, posted: make(chan func(), 4)}), p
}

// The password book card edits and saves the settings (through Gio's input
// router, no real input).
func TestPasswordBookCard(t *testing.T) {
	s, path := testSettings(t)
	s.page.Value = pagePasswords
	th := NewTheme()
	var r input.Router
	var ops op.Ops
	frame := func(focus any) {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(700, 2000)), Now: time.Now()}
		s.Layout(gtx, th)
		if focus != nil {
			gtx.Execute(key.FocusCmd{Tag: focus})
		}
		r.Frame(&ops)
	}
	typeIn := func(tag any, text string) {
		frame(tag)
		frame(nil)
		r.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 1 << 20}, Text: text})
		frame(nil)
		frame(nil)
	}
	saved := func() config.PasswordBookSettings {
		t.Helper()
		c, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return c.PasswordBook
	}

	typeIn(&s.passwords, "abc\r\n\n 密码 1\nabc\n")
	if got := saved().Passwords; !slices.Equal(got, []string{"abc", " 密码 1"}) {
		t.Errorf("passwords %q", got)
	}
	typeIn(&s.concurrency, "8")
	if got := saved().MaxConcurrency; got != 8 {
		t.Errorf("concurrency %d, want 8", got)
	}
	for _, bad := range []string{"0", "99", ""} {
		typeIn(&s.concurrency, bad)
		if got := saved().MaxConcurrency; got != 8 {
			t.Errorf("concurrency %d after %q, want 8", got, bad)
		}
		typeIn(&s.passwords, "abc") // leave the field
		if got := s.concurrency.Text(); got != "8" {
			t.Errorf("field shows %q after %q, want 8", got, bad)
		}
	}

	// the segments of the mode, found by their labels
	click := func(label string) {
		t.Helper()
		for _, n := range r.AppendSemantics(nil) {
			if n.Desc.Label == label {
				p := n.Desc.Bounds.Min.Add(image.Pt(5, 5)) // on the text: its bounds are not tight
				pos := f32.Pt(float32(p.X), float32(p.Y))
				r.Queue(
					pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos},
					pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos},
				)
				frame(nil)
				frame(nil)
				return
			}
		}
		t.Fatalf("no %q on the page", label)
	}
	for _, c := range bookModeChoices {
		if click(T(c.label)); saved().Mode != c.m {
			t.Errorf("clicked %q: mode %q", c.label, saved().Mode)
		}
	}

	// without automatic tries the number of attempts is locked; the list is not
	click(T("Choose from a list"))
	typeIn(&s.concurrency, "3")
	if got := saved().MaxConcurrency; got != 8 {
		t.Errorf("concurrency %d edited while automatic tries are off", got)
	}
	typeIn(&s.passwords, "zzz")
	if got := saved().Passwords; !slices.Equal(got, []string{"zzz"}) {
		t.Errorf("passwords %q, want zzz", got)
	}
}

// The settings page is split into tabs, each showing its own cards.
func TestSettingsTabs(t *testing.T) {
	s, _ := testSettings(t)
	th := NewTheme()
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		s.Layout(layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(700, 2000)), Now: time.Now()}, th)
		r.Frame(&ops)
	}
	shown := func(label string) (image.Point, bool) {
		for _, n := range r.AppendSemantics(nil) {
			if n.Desc.Label == label {
				return n.Desc.Bounds.Min.Add(image.Pt(5, 5)), true
			}
		}
		return image.Point{}, false
	}
	frame()
	for _, c := range []struct{ tab, has, hasNot string }{
		{"Extraction", "Auto extraction rule", "Explorer context menu"},
		{"Password book", "Maximum simultaneous attempts", "Continuous extraction"},
		{"General", "Explorer context menu", "Maximum simultaneous attempts"},
	} {
		p, ok := shown(T(c.tab))
		if !ok {
			t.Fatalf("no tab %q", c.tab)
		}
		pos := f32.Pt(float32(p.X), float32(p.Y))
		r.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: pos},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pos},
		)
		frame()
		frame()
		if _, ok := shown(T(c.has)); !ok {
			t.Errorf("tab %q: no %q", c.tab, c.has)
		}
		if _, ok := shown(T(c.hasNot)); ok {
			t.Errorf("tab %q shows %q", c.tab, c.hasNot)
		}
	}
}

// A password saved after an extraction is written to the settings file (once)
// and shown on the settings page.
func TestAddPassword(t *testing.T) {
	s, path := testSettings(t, "abc")
	s.st.addPassword("secret")
	s.st.addPassword("secret")
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.PasswordBook.Passwords; !slices.Equal(got, []string{"abc", "secret"}) {
		t.Fatalf("saved %q", got)
	}
	var ops op.Ops
	var r input.Router
	s.Layout(layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(700, 2000)), Now: time.Now()}, NewTheme())
	if got := s.passwords.Text(); got != "abc\nsecret" {
		t.Errorf("settings field %q", got)
	}
}

// The planner's "save" choice goes into the plans of typed passwords only;
// the engine saves them once the archive is extracted.
func TestPlannerSavePassword(t *testing.T) {
	prof := &profile{}
	saved := &planItem{password: "secret", typed: true, prof: prof}
	saved.in.save.Value = true
	notSaved := &planItem{password: "typed", typed: true, prof: prof}
	fromBook := &planItem{password: "book", prof: prof}
	fromBook.in.save.Value = true // left over: not typed
	_, plans := jobsFor([]*planItem{saved, notSaved, fromBook}, batchOptions{})
	for i, want := range []bool{true, false, false} {
		if plans[i].SavePassword != want {
			t.Errorf("plan %d: %+v", i, plans[i])
		}
	}
}

// The hint under the disabled extract button.
func TestExtractHint(t *testing.T) {
	enc := &engine.Analysis{Encrypted: true}
	p := &planner{items: []*planItem{{an: &engine.Analysis{}}, {an: enc, password: "x"}}}
	if h := p.extractHint(); h != "" {
		t.Errorf("hint %q with every password known", h)
	}
	p.items = append(p.items, &planItem{an: enc, checking: true})
	if h := p.extractHint(); h != T("Checking the password…") {
		t.Errorf("checking: hint %q", h)
	}
	p.items = append(p.items, &planItem{locked: true}, &planItem{an: enc})
	if h, want := p.extractHint(), N("Enter the password of {{.Count}} encrypted archive first",
		"Enter the passwords of {{.Count}} encrypted archives first", 2); h != want {
		t.Errorf("missing: hint %q, want %q", h, want)
	}
}

// Extraction waits until every encrypted archive has a password, checked
// where the format allows it.
func TestPlannerNeedsPassword(t *testing.T) {
	enc := &engine.Analysis{Encrypted: true}
	for _, c := range []struct {
		name         string
		it           planItem
		needs, field bool
	}{
		{"plain", planItem{an: &engine.Analysis{}}, false, false},
		{"reading", planItem{loading: true}, false, false},
		{"names locked", planItem{locked: true}, true, true},
		{"names unlocking", planItem{loading: true, password: "x", typed: true}, true, false},
		{"content locked", planItem{an: enc}, true, true},
		{"trying the book", planItem{an: enc, checking: true}, true, true},
		{"checked", planItem{an: enc, password: "x", typed: true}, false, false},
		{"from the book", planItem{an: enc, password: "x"}, false, false},
		{"untestable, typed", planItem{an: enc, password: "x", typed: true, unverified: true}, false, true},
		{"check failed", planItem{an: enc, password: "x", typed: true, unverified: true, checkErr: true}, false, true},
		{"cannot preview", planItem{err: "broken"}, false, false},
	} {
		if got := c.it.needsPassword(); got != c.needs {
			t.Errorf("%s: needsPassword %v", c.name, got)
		}
		if got := c.it.showField(); got != c.field {
			t.Errorf("%s: showField %v", c.name, got)
		}
	}
	p := &planner{items: []*planItem{{an: &engine.Analysis{}}, {an: enc, password: "x"}}}
	if !p.canExtract() {
		t.Error("cannot extract with every password known")
	}
	p.items = append(p.items, &planItem{an: enc})
	if p.canExtract() {
		t.Error("can extract with a password missing")
	}
	if (&planner{}).canExtract() {
		t.Error("can extract nothing")
	}
}

// A typed password that could not be checked (not wrong) is taken unchecked;
// editing it drops it until Enter checks it again.
func TestPlannerCheckFailed(t *testing.T) {
	testable := sevenzip.Listing{HeadersEncrypted: true} // any Testable listing
	it := &planItem{an: &engine.Analysis{Encrypted: true}, listing: testable,
		password: "x", typed: true, unverified: true, checkErr: true}
	it.in.init()
	it.in.ed.SetText("xy")
	p := &planner{}
	p.submitPassword(it, false)
	if it.password != "" || it.checkErr || !it.needsPassword() {
		t.Errorf("after an edit: %+v", it)
	}
}

// The planner's lock icon: closed while the password is unknown, open once
// it is typed or found in the book, a spinner while it is looked for or
// checked, none for plain archives.
func TestLockState(t *testing.T) {
	enc := &engine.Analysis{Encrypted: true}
	for i, c := range []struct {
		it                        planItem
		encrypted, unlocked, busy bool
	}{
		{planItem{an: &engine.Analysis{}}, false, false, false},
		{planItem{loading: true}, false, false, false},
		{planItem{locked: true}, true, false, false},
		{planItem{loading: true, password: "x", typed: true}, true, false, true}, // listing the names with it
		{planItem{an: enc}, true, false, false},
		{planItem{an: enc, checking: true, tryingBook: true}, true, false, false}, // the book button spins
		{planItem{an: enc, checking: true}, true, false, true},
		{planItem{an: enc, password: "secret"}, true, true, false},
		{planItem{an: enc, password: "secret", typed: true, unverified: true}, true, false, false},
	} {
		if e, u, b := c.it.lockState(); e != c.encrypted || u != c.unlocked || b != c.busy {
			t.Errorf("case %d: got %v %v %v", i, e, u, b)
		}
	}
}

// TestShotPlannerRows renders planner file rows with the lock icons to a PNG
// file when TIDY_SHOT names a directory.
func TestShotPlannerRows(t *testing.T) {
	dir := os.Getenv("TIDY_SHOT")
	if dir == "" {
		t.Skip("set TIDY_SHOT to a directory")
	}
	defer i18n.Set("")
	i18n.Set("zh")
	s, _ := testSettings(t)
	p := newPlanner(s.st, func() *profile { return newProfile(s.st.cfg, config.RuleAsk) })
	an := func(enc bool) *engine.Analysis {
		a, err := engine.FromEntries([]sevenzip.Entry{{Path: "a.txt"}, {Path: "b.txt"}})
		if err != nil {
			t.Fatal(err)
		}
		a.Encrypted = enc
		return &a
	}
	testable := sevenzip.Listing{HeadersEncrypted: true} // any Testable listing
	p.items = []*planItem{
		{set: archive.Set{First: "plain.zip"}, an: an(false)},
		{set: archive.Set{First: "content-tried.7z"}, an: an(true), listing: testable, bookTried: true},
		{set: archive.Set{First: "content-book.7z"}, an: an(true), listing: testable, checking: true, tryingBook: true},
		{set: archive.Set{First: "content-wrong.7z"}, an: an(true), listing: testable, pwErr: T("Wrong password, please try again.")},
		{set: archive.Set{First: "content-unlocked.7z"}, an: an(true), password: "x", typed: true},
		{set: archive.Set{First: "solid.rar"}, an: an(true), password: "x", typed: true, unverified: true},
		{set: archive.Set{First: "solid-open.rar"}, an: an(true)},
		{set: archive.Set{First: "names-locked.7z"}, locked: true, bookTried: true},
	}
	s.st.cfg.PasswordBook.Mode = config.PasswordAuto
	s.st.cfg.PasswordBook.Passwords = []string{"abc", "密码123"}
	prof := p.session()
	for _, it := range p.items {
		it.prof = prof
		it.in.init()
		// as planner.update does
		if !it.tryingBook {
			it.in.setChoices(s.st.cfg.PasswordBook.Passwords)
		}
		it.in.trying, it.in.tried = it.tryingBook, it.bookTried
	}
	p.items[3].in.ed.SetText("wrong")
	p.items[5].in.ed.SetText("x")
	p.items[5].in.save.Value = true
	p.items[6].in.open = true
	p.items[1].in.open = true // tried: the list says so
	sz := image.Pt(600, 860)  // the width of the small task window
	win, err := headless.NewWindow(sz.X, sz.Y)
	if err != nil {
		t.Skip(err)
	}
	defer win.Release()
	var ops op.Ops
	var r input.Router
	gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(sz), Now: time.Now()}
	paintBg(gtx)
	th := NewTheme()
	gtx.Constraints.Min = image.Point{}
	layout.UniformInset(8).Layout(gtx, func(gtx C) D {
		var rows []layout.FlexChild
		for i := range p.items {
			rows = append(rows, layout.Rigid(func(gtx C) D { return p.fileRow(gtx, th, i) }))
		}
		rows = append(rows, vgap(16), layout.Rigid(func(gtx C) D { return p.footer(gtx, th) }))
		return col(gtx, rows...)
	})
	if err := win.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: sz})
	if err := win.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Create(filepath.Join(dir, "planner-rows.png"))
	png.Encode(f, img)
	f.Close()
}

// TestShotPasswordBook renders the password book card to PNG files when
// TIDY_SHOT names a directory.
func TestShotPasswordBook(t *testing.T) {
	dir := os.Getenv("TIDY_SHOT")
	if dir == "" {
		t.Skip("set TIDY_SHOT to a directory")
	}
	defer i18n.Set("")
	i18n.Set("zh")
	th := NewTheme()
	var long []string
	for i := range 30 {
		long = append(long, fmt.Sprintf("password-%d %s", i, strings.Repeat("x", i)))
	}
	for name, c := range map[string]struct {
		passwords []string
		mode      config.PasswordMode
	}{"few": {[]string{"abc", "密码123"}, config.PasswordAuto}, "long": {long, config.PasswordAuto},
		"empty": {nil, config.PasswordAuto}, "manual": {[]string{"abc"}, config.PasswordManual}} {
		s, _ := testSettings(t, c.passwords...)
		s.bookMode.Value = string(c.mode)
		sz := image.Pt(640, 640)
		win, err := headless.NewWindow(sz.X, sz.Y)
		if err != nil {
			t.Skip(err)
		}
		var ops op.Ops
		var r input.Router
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(sz), Now: time.Now()}
		paintBg(gtx)
		gtx.Constraints.Min = image.Point{}
		layout.UniformInset(16).Layout(gtx, func(gtx C) D { return s.passwordBookCard(gtx, th) })
		if err := win.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: sz})
		if err := win.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		f, _ := os.Create(filepath.Join(dir, "book-"+name+".png"))
		png.Encode(f, img)
		f.Close()
		win.Release()
	}
}
