// Package ui implements the Gio user interface.
package ui

import (
	"image"
	"runtime/debug"
	"strings"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/config"
	"tidyunpack/internal/winx"
)

const appName = appinfo.Name

// Version is the git tag stamped by `go build` (Go ≥ 1.24), without the
// "v"; commits after a tag get a pseudo-version, builds without git info "dev".
var Version = func() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return strings.TrimPrefix(bi.Main.Version, "v")
	}
	return "dev"
}()

func (t *Theme) list(gtx C, l *widget.List, n int, el layout.ListElement) D {
	ls := material.List(t.Theme, l)
	ls.Indicator.Color = colBorderHi
	ls.Indicator.HoverColor = colFaint
	ls.Indicator.MinorWidth = 4
	return ls.Layout(gtx, n, el)
}

func paintBg(gtx C) {
	paint.Fill(gtx.Ops, colBg)
}

// loop runs a window event loop with the given frame function.
func loop(w *app.Window, drain func(), onHWND func(uintptr), frame func(gtx C)) error {
	var ops op.Ops
	var hwnd uintptr
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if hwnd != 0 {
				winx.DisableFileDrop(hwnd)
			}
			return e.Err
		case app.Win32ViewEvent:
			if e.Valid() {
				hwnd = e.HWND
				if onHWND != nil {
					// Must not run synchronously: Gio's window thread is blocked until
					// we return to w.Event(), while drop registration needs that thread
					// (w.Run / SendMessage) -> deadlock ("not responding").
					go onHWND(hwnd)
				}
			}
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			paintBg(gtx)
			if drain != nil {
				drain()
			}
			frame(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// ---- main window -------------------------------------------------------

type mainWindow struct {
	st       *state
	th       *Theme
	host     *modalHost
	tasks    *tasks
	home     *home
	settings *settings
	about    *about
	wizard   *wizard
	tab      int // tabHome, tabSettings, tabAbout
	nav      [3]widget.Clickable
	accept   atomic.Bool // drops are accepted (no wizard / dialog)
}

// RunMain opens the configuration / extraction window. Blocks until closed.
func RunMain(cfg *config.Config, openSettings bool) error {
	w := new(app.Window)
	w.Option(app.Title(appName), app.Size(960, 720), app.MinSize(760, 560))
	w.Perform(system.ActionCenter)
	m := &mainWindow{th: NewTheme()}
	m.st = newState(cfg, w)
	m.host = &modalHost{inv: w.Invalidate, raise: raiser(w)}
	m.tasks = newTasks(m.st, m.host)
	// called while the home page is drawn: the settings appear in the next frame
	m.home = newHome(m.st, m.tasks, func() {
		m.tab = 1
		m.settings.load()
		m.st.invalidate()
	})
	m.settings = newSettings(m.st)
	m.about = newAbout(m.st, m.host)
	m.about.upd.start(true)
	if openSettings {
		m.tab = 1
	}
	if needsWizard(m.st) {
		m.wizard = newWizard(m.st, func() {
			m.wizard = nil
			m.settings.load()
			m.st.invalidate() // the wizard drew itself in this frame
		})
	}
	drops := make(chan []string, 8)
	activations := make(chan bool, 4) // another start of the main window: open the settings?
	defer m.tasks.shutdown()
	return loop(w, m.st.drain,
		func(hwnd uintptr) {
			winx.OnActivate(hwnd, config.Key(cfg.Path()), func(settings bool) {
				select {
				case activations <- settings:
				default:
				}
				go w.Perform(system.ActionRaise) // restores a minimized window too
			})
			// Callbacks run on the window thread: never block on the UI goroutine.
			h := winx.DropHandler{
				Enter: func(files []string) bool {
					if !m.accept.Load() {
						return false
					}
					m.st.drag.Store(int32(len(files)))
					w.Invalidate()
					return true
				},
				Leave: func() { m.st.drag.Store(0); w.Invalidate() },
				Drop: func(p []string) {
					select {
					case drops <- p:
					default:
					}
					w.Invalidate()
				},
			}
			ok := false
			w.Run(func() { ok = winx.RegisterDropTarget(hwnd, h) })
			if !ok { // e.g. elevated: plain WM_DROPFILES, without hover feedback
				winx.EnableFileDrop(hwnd, h.Drop)
			}
		},
		func(gtx C) {
		drain:
			for {
				select {
				case p := <-drops:
					if m.wizard == nil {
						m.tab = 0
						m.st.drag.Store(0)
						m.home.AddFiles(p)
					}
				case settings := <-activations:
					if settings && m.wizard == nil {
						m.tab = 1
					}
				default:
					break drain
				}
			}
			m.layout(gtx)
		})
}

func (m *mainWindow) layout(gtx C) D {
	th := m.th
	m.accept.Store(m.wizard == nil && m.host.top() == nil && m.st.sevenZipOK())
	if m.wizard != nil {
		return m.wizard.Layout(gtx, th)
	}
	for i := range m.nav {
		if m.nav[i].Clicked(gtx) {
			m.tab = i
			if i == 1 {
				m.settings.load()
			}
		}
	}
	return m.host.Layout(gtx, th, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return m.rail(gtx) }),
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min = gtx.Constraints.Max
				// the idle home page has its own drop zone; elsewhere an overlay
				// shows that the dragged files will be added
				overlay := m.st.dragging() && !(m.tab == 0 && m.home.planner.empty())
				return layout.Stack{}.Layout(gtx,
					layout.Expanded(func(gtx C) D {
						switch m.tab {
						case 1:
							return m.settings.Layout(gtx, th)
						case 2:
							return m.about.Layout(gtx, th)
						}
						return m.home.Layout(gtx, th)
					}),
					layout.Expanded(func(gtx C) D {
						if !overlay {
							return D{}
						}
						return dropOverlay(gtx, th, m.st.dragCount())
					}),
				)
			}),
		)
	})
}

// dropOverlay covers the page while files are dragged over the window.
func dropOverlay(gtx C, th *Theme, count int) D {
	sz := gtx.Constraints.Min
	func() {
		defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
		c := colAccentSoft
		c.A = 0xEE
		paint.Fill(gtx.Ops, c)
	}()
	in := gtx.Dp(14)
	inner := image.Pt(sz.X-2*in, sz.Y-2*in)
	st := offset(gtx, in, in)
	strokeRRect(gtx, inner, gtx.Dp(12), float32(gtx.Dp(2)), colAccent)
	st.Pop()
	g := gtx
	g.Constraints = layout.Exact(sz)
	layout.Center.Layout(g, func(gtx C) D {
		return row(gtx,
			layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 30) }),
			hgap(14),
			layout.Rigid(func(gtx C) D {
				return col(gtx,
					layout.Rigid(th.Heading(T("Release to add")).Layout),
					vgap(2),
					layout.Rigid(th.Muted(N("{{.Count}} item", "{{.Count}} items", count)).Layout),
				)
			}),
		)
	})
	return D{Size: sz}
}

func (m *mainWindow) rail(gtx C) D {
	th := m.th
	w := gtx.Dp(196)
	h := gtx.Constraints.Max.Y
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	func() {
		defer clip.Rect{Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, colRail)
	}()
	func() {
		defer clip.Rect{Min: image.Pt(w-gtx.Dp(1), 0), Max: image.Pt(w, h)}.Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, colBorder)
	}()
	return layout.Inset{Top: 22, Bottom: 16, Left: 12, Right: 13}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10, Bottom: 22}.Layout(gtx, func(gtx C) D {
					return row(gtx,
						layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 22) }),
						hgap(8),
						layout.Rigid(th.Heading(appName).Layout),
					)
				})
			}),
			layout.Rigid(func(gtx C) D { return th.NavItem(gtx, &m.nav[0], icHome, T("Home"), m.tab == 0) }),
			vgap(4),
			layout.Rigid(func(gtx C) D { return th.NavItem(gtx, &m.nav[1], icSettings, T("Settings"), m.tab == 1) }),
			vgap(4),
			layout.Rigid(func(gtx C) D { return th.NavItem(gtx, &m.nav[2], icInfo, T("About"), m.tab == 2) }),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10, Bottom: 6}.Layout(gtx, func(gtx C) D { return m.about.upd.badgeLayout(gtx, th) })
			}),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10}.Layout(gtx, th.Small(T("Version {{.Version}}", "Version", Version)).Layout)
			}),
		)
	})
}
