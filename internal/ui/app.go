// Package ui implements the Gio user interface.
package ui

import (
	"image"
	"log/slog"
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

// loop runs a window event loop with the given frame function. The palette
// of th follows the theme setting of cfg (and the system, see
// watchSystemTheme), the title bar included.
func loop(w *app.Window, th *Theme, cfg *config.Config, drain func(), onHWND func(uintptr), frame func(gtx C)) error {
	var ops op.Ops
	var hwnd uintptr
	// The colors are set right away: at Win32ViewEvent the window is shown
	// and active already, and its thread waits for us; it activates it again
	// after, which does not repaint the title bar. The repaint needs the
	// window thread: like onHWND, not synchronously.
	titleBar := func(hwnd uintptr, dark bool) {
		winx.SetDarkTitleBar(hwnd, dark)
		go w.Run(func() { winx.RepaintTitleBar(hwnd) })
	}
	// Scale the window icons were last drawn for: they are drawn again, at
	// the new pixel sizes, when the window moves to a monitor of another DPI.
	var iconScale float32
	watchSystemTheme(w.Invalidate)
	th.sync(cfg.UI.Theme) // the system mode may have been read just now
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if hwnd != 0 {
				winx.SetRecycleOwner(0)
				winx.DisableFileDrop(hwnd)
			}
			if e.Err != nil {
				slog.Error("window destroyed with an error", "err", e.Err)
			} else {
				slog.Info("window closed")
			}
			return e.Err
		case app.Win32ViewEvent:
			if e.Valid() {
				slog.Debug("window created", "hwnd", e.HWND)
				hwnd = e.HWND
				iconScale = 0 // set the window icons with the next frame
				winx.SetRecycleOwner(hwnd)
				titleBar(hwnd, th.dark)
				if onHWND != nil {
					// Must not run synchronously: Gio's window thread is blocked until
					// we return to w.Event(), while drop registration needs that thread
					// (w.Run / SendMessage) -> deadlock ("not responding").
					go onHWND(hwnd)
				}
			}
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			if drain != nil {
				drain()
			}
			if th.sync(cfg.UI.Theme) && hwnd != 0 {
				titleBar(hwnd, th.dark)
			}
			if hwnd != 0 && e.Metric.PxPerDp != iconScale {
				iconScale = e.Metric.PxPerDp
				h := hwnd
				// WM_SETICON needs the window thread, which waits for this frame:
				// like titleBar, not synchronously.
				go w.Run(func() {
					winx.SetWindowIcons(h, func(side int) image.Image { return rasterizeBrand(side) })
				})
			}
			th.room.begin(gtx)
			paintBg(gtx)
			frame(gtx)
			th.room.end(gtx)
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
	tab      int // index in navTabs
	nav      [len(navTabs)]widget.Clickable
	accept   atomic.Bool // drops are accepted (no wizard / dialog)
}

// The pages of the navigation rail, in its order.
const (
	tabHome = iota
	tabExtraction
	tabPasswords
	tabGeneral
	tabAbout
)

var navTabs = [...]struct {
	icon       *widget.Icon
	label      string
	isSettings bool
	page       settingsPage // the settings page shown, with isSettings
}{
	tabHome:       {icUnarch, M("Extract"), false, 0},
	tabExtraction: {icRules, M("Rules"), true, pageExtraction},
	tabPasswords:  {icKey, M("Password book"), true, pagePasswords},
	tabGeneral:    {icSettings, M("General"), true, pageGeneral},
	tabAbout:      {icInfo, M("About"), false, 0},
}

// showTab switches to a page; the settings pages show the current config.
func (m *mainWindow) showTab(tab int) {
	if navTabs[m.tab].isSettings {
		m.settings.commit() // what was typed on the page that is left
	}
	if navTabs[tab].isSettings && !navTabs[m.tab].isSettings {
		m.settings.load()
	}
	m.tab = tab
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
	// called while the home page is drawn (7-Zip is not usable): the settings
	// appear in the next frame
	m.home = newHome(m.st, m.tasks, func() {
		m.showTab(tabGeneral)
		m.st.invalidate()
	})
	m.settings = newSettings(m.st)
	m.about = newAbout(m.st, m.host)
	m.about.upd.start(true)
	if openSettings {
		m.tab = tabGeneral
	}
	slog.Info("main window opening", "settingsPage", openSettings)
	if needsWizard(m.st) {
		slog.Info("first run: showing the setup wizard")
		m.wizard = newWizard(m.st, func() {
			m.wizard = nil
			m.settings.load()
			m.st.invalidate() // the wizard drew itself in this frame
		})
	}
	drops := make(chan []string, 8)
	activations := make(chan bool, 4) // another start of the main window: open the settings?
	defer m.tasks.shutdown()
	defer m.settings.commit() // the window closes: what was typed is kept
	return loop(w, m.th, cfg, m.st.drain,
		func(hwnd uintptr) {
			winx.OnActivate(hwnd, config.Key(cfg.Path()), func(settings bool) {
				slog.Info("activated by another start", "settingsPage", settings)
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
						slog.Warn("dropped files ignored: too many drops pending", "files", len(p))
					}
					w.Invalidate()
				},
			}
			ok := false
			w.Run(func() { ok = winx.RegisterDropTarget(hwnd, h) })
			if !ok { // e.g. elevated: plain WM_DROPFILES, without hover feedback
				slog.Warn("OLE drop target not registered, using WM_DROPFILES")
				winx.EnableFileDrop(hwnd, h.Drop)
			}
		},
		func(gtx C) {
		drain:
			for {
				select {
				case p := <-drops:
					if m.wizard != nil {
						slog.Info("dropped files ignored while the setup wizard is shown", "files", len(p))
					} else {
						slog.Info("files dropped", "files", p)
						m.showTab(tabHome)
						m.st.drag.Store(0)
						m.home.AddFiles(p)
					}
				case settings := <-activations:
					if settings && m.wizard == nil {
						m.showTab(tabGeneral)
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
			m.showTab(i)
		}
	}
	return m.host.Layout(gtx, th, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return m.rail(gtx) }),
			layout.Flexed(1, func(gtx C) D {
				gtx.Constraints.Min = gtx.Constraints.Max
				// the idle home page has its own drop zone; elsewhere an overlay
				// shows that the dragged files will be added
				overlay := m.st.dragging() && !(m.tab == tabHome && m.home.planner.empty())
				return layout.Stack{}.Layout(gtx,
					layout.Expanded(func(gtx C) D {
						switch t := navTabs[m.tab]; {
						case t.isSettings:
							return m.settings.Layout(gtx, th, t.page)
						case m.tab == tabAbout:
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
			layout.Rigid(func(gtx C) D { return brandLogo(gtx, 30) }),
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
		children := []layout.FlexChild{
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10, Bottom: 22}.Layout(gtx, func(gtx C) D {
					return row(gtx,
						layout.Rigid(func(gtx C) D { return brandLogo(gtx, 22) }),
						hgap(8),
						layout.Rigid(th.Heading(appName).Layout),
					)
				})
			}),
		}
		for i, t := range navTabs {
			if i > 0 {
				children = append(children, vgap(4))
			}
			children = append(children, layout.Rigid(func(gtx C) D {
				return th.NavItem(gtx, &m.nav[i], t.icon, T(t.label), m.tab == i)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, append(children,
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10, Bottom: 6}.Layout(gtx, func(gtx C) D { return m.about.upd.badgeLayout(gtx, th) })
			}),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10}.Layout(gtx, th.Small(T("Version {{.Version}}", "Version", Version)).Layout)
			}),
		)...)
	})
}
