package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

// ---- screenshots ----------------------------------------------------------
//
// RenderShot draws a window off screen with made-up archives, for the README
// screenshots (tools/screenshots). Nothing runs: no 7-Zip, no registry, no
// files are read, nothing is saved.

// ShotScene is the window a screenshot shows.
type ShotScene int

const (
	ShotHome    ShotScene = iota // main window, Extract tab with archives in the preview
	ShotPreview                  // task window of "Preview and extract…"
	// ShotContextMenu is the first of Archives right-clicked in Explorer, the
	// classic menu open on our submenu; cropped, without a frame.
	ShotContextMenu
)

// ShotArchive is a made-up archive: its path and its content as 7z lists it.
type ShotArchive struct {
	Path    string
	Entries []sevenzip.Entry
	Mode    config.Action // preview mode, "" = the choice of the default rule
}

// Shot describes a screenshot.
type Shot struct {
	Scene    ShotScene
	Archives []ShotArchive // none: the idle home page (drop zone); at least one for ShotPreview
	Selected int           // index of the archive shown in the preview
	Size     image.Point   // client area, dp
	Scale    float32       // pixels per dp
	TitleBar bool          // draw a Windows 11 style frame: title bar, rounded corners, border
	// SevenZipVersion is shown in the status bar of the main window ("" = 25.01).
	SevenZipVersion string
}

// RenderShot renders s. The image is transparent outside the rounded
// corners of the frame (TitleBar).
func RenderShot(s Shot) (*image.RGBA, error) {
	if len(s.Archives) == 0 && s.Scene == ShotPreview {
		return nil, errors.New("the preview needs an archive")
	}
	if s.Scale <= 0 {
		s.Scale = 1
	}
	if s.SevenZipVersion == "" { // 7-Zip must look usable, or extracting is disabled
		s.SevenZipVersion = "26.02"
	}
	defer func(f func(string) bool) { pathExists = f }(pathExists)
	pathExists = func(string) bool { return false }
	defer func(f func(string, int, func(string) bool) ([]os.DirEntry, bool, error)) { sampleDir = f }(sampleDir)
	sampleDir = func(string, int, func(string) bool) ([]os.DirEntry, bool, error) { return nil, false, nil }

	cfg := config.Default()
	cfg.Integration.SevenZipPath = `C:\Program Files\7-Zip\7z.exe`
	cfg.UI.Theme = config.ThemeLight
	st := &state{cfg: cfg, posted: make(chan func(), 64), menu: winx.MenuInstalled,
		sz: szStatus{path: cfg.Integration.SevenZipPath, version: s.SevenZipVersion}}
	th := NewTheme()
	th.setDark(false) // the palette is global: the light one
	prof := newProfile(cfg, cfg.Rule.Global)

	var page func(gtx C) D
	switch s.Scene {
	case ShotHome:
		host := &modalHost{inv: func() {}}
		m := &mainWindow{th: th, st: st, host: host}
		m.tasks = newTasks(st, host)
		m.home = newHome(st, m.tasks, func() {})
		m.settings = newSettings(st)
		m.about = newAbout(st, host)
		if err := shotFill(m.home.planner, s, prof); err != nil {
			return nil, err
		}
		page = m.layout
	case ShotPreview:
		p := newPlanner(st, func() *profile { return prof })
		p.compact = true
		if err := shotFill(p, s, prof); err != nil {
			return nil, err
		}
		page = func(gtx C) D {
			p.update(gtx) // as RunTask: sets the mode switch of the selected archive
			return choosePage(gtx, th, p)
		}
	case ShotContextMenu:
		m := shotMenuScene(s)
		page = func(gtx C) D { return m.layout(gtx, th) }
		s.TitleBar = false
	default:
		return nil, errors.New("unknown scene")
	}

	metric := unit.Metric{PxPerDp: s.Scale, PxPerSp: s.Scale}
	client := image.Pt(metric.Dp(unit.Dp(s.Size.X)), metric.Dp(unit.Dp(s.Size.Y)))
	titleH := 0
	if s.TitleBar {
		titleH = metric.Dp(32)
	}
	full := image.Pt(client.X, client.Y+titleH)
	win, err := headless.NewWindow(full.X, full.Y)
	if err != nil {
		return nil, err
	}
	defer win.Release()

	var ops op.Ops
	var router input.Router
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// a few frames: lists and trees settle after the first one
	for range 3 {
		ops.Reset()
		gtx := C{Ops: &ops, Now: now, Metric: metric, Constraints: layout.Exact(full), Source: router.Source()}
		func() {
			if s.TitleBar {
				defer clip.UniformRRect(image.Rectangle{Max: full}, gtx.Dp(8)).Push(gtx.Ops).Pop()
				shotTitleBar(gtx, th, image.Pt(full.X, titleH))
			}
			func() {
				defer op.Offset(image.Pt(0, titleH)).Push(gtx.Ops).Pop()
				defer clip.Rect{Max: client}.Push(gtx.Ops).Pop()
				g := gtx
				g.Constraints = layout.Exact(client)
				th.room.begin(g)
				paintBg(g)
				page(g)
				th.room.end(g)
			}()
			if s.TitleBar {
				strokeRRect(gtx, full, gtx.Dp(8), float32(max(1, gtx.Dp(1))), color.NRGBA{A: 0x40})
			}
		}()
		router.Frame(&ops)
		now = now.Add(time.Second / 60)
	}
	if err := win.Frame(&ops); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rectangle{Max: full})
	if err := win.Screenshot(img); err != nil {
		return nil, err
	}
	return img, nil
}

// shotFill puts the archives of s in the preview p, as if 7-Zip had listed
// them.
func shotFill(p *planner, s Shot, prof *profile) error {
	if len(s.Archives) == 0 {
		return nil // the idle page
	}
	p.added = prof
	p.del.Value, p.cont.Value = prof.del, prof.cont
	for _, a := range s.Archives {
		it := &planItem{set: archive.Set{First: a.Path, Volumes: []string{a.Path}},
			name: archive.BaseName(a.Path), prof: prof, src: newTreeView(), res: newTreeView()}
		it.in.init()
		an, err := engine.FromEntries(a.Entries)
		p.inspected(it, an, sevenzip.Listing{Entries: a.Entries}, err)
		if a.Mode != "" {
			k, ok := modeKeep(planMode(a.Mode), it.an)
			if !ok {
				return fmt.Errorf("%s: mode %q is not offered for %s", a.Path, a.Mode, an.Shape)
			}
			it.setKeep(k)
			it.mode = planMode(a.Mode)
		}
		p.items = append(p.items, it)
	}
	p.cur = max(0, min(s.Selected, len(p.items)-1))
	return nil
}

// shotTitleBar draws a Windows 11 style title bar: icon, title and the
// caption buttons.
func shotTitleBar(gtx C, th *Theme, size image.Point) {
	bg, fg := rgb(0xFFFFFF), rgb(0x1A1A1A)
	func() {
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, bg)
	}()
	// the caption buttons are as tall as the bar: the rest is centred on it
	gtx.Constraints = layout.Constraints{Min: image.Pt(size.X, 0), Max: size}
	caption := func(draw func(p *clip.Path, c f32.Point, r float32)) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			sz := image.Pt(gtx.Dp(46), size.Y)
			c := f32.Pt(float32(sz.X)/2, float32(sz.Y)/2)
			r := float32(gtx.Dp(5)) // half the glyph size
			var p clip.Path
			p.Begin(gtx.Ops)
			draw(&p, c, r)
			paint.FillShape(gtx.Ops, fg, clip.Stroke{Path: p.End(), Width: float32(max(1, gtx.Dp(1)))}.Op())
			return D{Size: sz}
		})
	}
	layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		hgap(12),
		layout.Rigid(func(gtx C) D { return brandLogo(gtx, 16) }),
		hgap(10),
		layout.Rigid(th.Text(12, fg, appName).Layout),
		layout.Flexed(1, layout.Spacer{}.Layout),
		caption(func(p *clip.Path, c f32.Point, r float32) { // minimize
			p.MoveTo(f32.Pt(c.X-r, c.Y))
			p.LineTo(f32.Pt(c.X+r, c.Y))
		}),
		caption(func(p *clip.Path, c f32.Point, r float32) { // maximize
			p.MoveTo(f32.Pt(c.X-r, c.Y-r))
			p.LineTo(f32.Pt(c.X+r, c.Y-r))
			p.LineTo(f32.Pt(c.X+r, c.Y+r))
			p.LineTo(f32.Pt(c.X-r, c.Y+r))
			p.Close()
		}),
		caption(func(p *clip.Path, c f32.Point, r float32) { // close
			p.MoveTo(f32.Pt(c.X-r, c.Y-r))
			p.LineTo(f32.Pt(c.X+r, c.Y+r))
			p.MoveTo(f32.Pt(c.X+r, c.Y-r))
			p.LineTo(f32.Pt(c.X-r, c.Y+r))
		}),
	)
}
