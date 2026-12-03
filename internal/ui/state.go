package ui

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"gioui.org/app"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

// Translation helpers (see package i18n).
var (
	T = i18n.T
	N = i18n.N
	M = i18n.M
)

// state is shared by all views of one window. cfg is only mutated on the UI
// goroutine; the status fields below are guarded by mu.
type state struct {
	cfg *config.Config
	exe string // our own executable, used for the context menu
	win *app.Window
	// task: a task window, which saves only what it changes (see update);
	// the main window owns the settings
	task bool

	mu        sync.Mutex
	szVersion string
	szErr     string
	menu      winx.MenuState
	saveErr   string

	pending atomic.Int32 // running background operations
	drag    atomic.Int32 // number of files dragged over the window, 0 = none
	posted  chan func()  // callbacks to run on the UI goroutine
	queued  atomic.Int32 // callbacks posted and not yet run
}

func newState(cfg *config.Config, w *app.Window) *state {
	exe, _ := os.Executable()
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	s := &state{cfg: cfg, exe: exe, win: w, posted: make(chan func(), 64)}
	s.refreshWith(cfg.Integration.SevenZipPath)
	return s
}

func (s *state) invalidate() { s.win.Invalidate() }

// post schedules f to run on the UI goroutine (before the next frame).
// Counted in queued until it has run: what the poster did before posting
// (e.g. a job then marked done) is never seen without the callback pending.
func (s *state) post(f func()) {
	s.queued.Add(1)
	s.posted <- f
	s.invalidate()
}

// drain runs posted callbacks; called by the window loop on each frame.
func (s *state) drain() {
	for {
		select {
		case f := <-s.posted:
			f()
			s.queued.Add(-1)
		default:
			return
		}
	}
}

// busy reports whether a background operation is running.
// dragging reports whether files are being dragged over the window.
func (s *state) dragging() bool { return s.drag.Load() > 0 }
func (s *state) dragCount() int { return int(s.drag.Load()) }

func (s *state) busy() bool { return s.pending.Load() > 0 }

// background runs f off the UI goroutine (registry writes, Explorer
// notifications and process launches can take a while) and redraws after.
func (s *state) background(f func()) {
	s.pending.Add(1)
	s.invalidate()
	go func() {
		defer func() {
			s.pending.Add(-1)
			s.invalidate()
		}()
		f()
	}()
}

// refreshWith re-checks the 7-Zip and context-menu status (blocking).
func (s *state) refreshWith(sevenZip string) {
	v, err := sevenzip.Version(sevenZip)
	menu := winx.ContextMenuState(s.exe)
	if menu == winx.MenuInstalled && winx.ContextMenuLabelsStale() {
		// labels are written at install time: keep them in sync silently
		winx.InstallContextMenu(s.exe)
	}
	s.mu.Lock()
	s.szVersion, s.szErr = v, ""
	if err != nil {
		s.szErr = err.Error()
	}
	s.menu = menu
	s.mu.Unlock()
}

// refresh re-checks the status in the background.
func (s *state) refresh() {
	p := s.cfg.Integration.SevenZipPath
	s.background(func() { s.refreshWith(p) })
}

func (s *state) status() (version, errMsg string, menu winx.MenuState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.szVersion, s.szErr, s.menu
}

func (s *state) sevenZipOK() bool {
	v, _, _ := s.status()
	return v != ""
}

// save writes the whole settings (main window).
func (s *state) save() {
	s.saved(s.cfg.Save())
}

// update applies f to the settings and saves them: all of them in the main
// window, only f's change in a task window, which must not write back the
// settings it read at start.
func (s *state) update(f func(*config.Config)) {
	if s.task {
		s.saved(s.cfg.Update(f))
		return
	}
	f(s.cfg)
	s.save()
}

func (s *state) saved(err error) {
	s.mu.Lock()
	s.saveErr = ""
	if err != nil {
		s.saveErr = T("Could not save the settings:") + " " + err.Error()
	}
	s.mu.Unlock()
}

// addPassword adds pw to the password book, if new, and saves it.
func (s *state) addPassword(pw string) {
	if pw == "" || slices.Contains(s.cfg.PasswordBook.Passwords, pw) {
		return
	}
	s.update(func(c *config.Config) {
		if b := &c.PasswordBook; !slices.Contains(b.Passwords, pw) {
			b.Passwords = append(b.Passwords, pw)
		}
	})
}

// setMenu installs / removes the context menu in the background; done (may
// be nil) receives the error on the background goroutine.
func (s *state) setMenu(on bool, done func(error)) {
	p := s.cfg.Integration.SevenZipPath
	s.background(func() {
		var err error
		if on {
			err = winx.InstallContextMenu(s.exe)
		} else {
			err = winx.UninstallContextMenu()
		}
		s.refreshWith(p)
		if done != nil {
			done(err)
		}
	})
}

// setTheme switches the color theme; the window loop applies it in the next
// frame.
func (s *state) setTheme(t config.Theme) {
	s.cfg.UI.Theme = t
	s.save()
	s.invalidate()
}

// setLanguage switches the UI language, and re-registers the context menu so
// its labels follow.
func (s *state) setLanguage(code string) {
	s.cfg.UI.Language = code
	s.save()
	i18n.Set(code)
	if _, _, menu := s.status(); menu == winx.MenuInstalled {
		s.setMenu(true, nil)
	}
	s.invalidate()
}
