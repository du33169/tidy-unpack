package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"gioui.org/app"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/logx"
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

	mu       sync.Mutex
	sz       szStatus           // the last check of a 7z path
	szGen    uint64             // bumped by each check: a superseded one is dropped
	szCancel context.CancelFunc // stops the running check
	menu     winx.MenuState
	saveErr  string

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
	s.refreshMenu()
	// the window opens at once; it shows the check of the saved path
	if p := cfg.Integration.SevenZipPath; p != "" {
		s.check7z(p)
	}
	return s
}

// szStatus is the result of checking the 7z executable at path.
type szStatus struct {
	path, version, err string
	checking           bool
}

// invalidate redraws the window (none in some tests).
func (s *state) invalidate() {
	if s.win != nil {
		s.win.Invalidate()
	}
}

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

// refreshMenu re-checks the context-menu status (blocking).
func (s *state) refreshMenu() {
	menu := winx.ContextMenuState(s.exe)
	if menu == winx.MenuInstalled && winx.ContextMenuLabelsStale() {
		// labels are written at install time: keep them in sync silently
		slog.Info("context menu labels are stale, re-installing")
		winx.InstallContextMenu(s.exe) // logs its errors
	}
	slog.Debug("context menu state", "state", menu)
	s.mu.Lock()
	s.menu = menu
	s.mu.Unlock()
}

// check7z checks the 7z executable at p in the background. It supersedes the
// check running: only the result of the latest one is kept.
func (s *state) check7z(p string) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if s.szCancel != nil {
		s.szCancel()
	}
	s.szGen++
	gen := s.szGen
	s.szCancel = cancel
	s.sz = szStatus{path: p, checking: true}
	s.mu.Unlock()
	go func() {
		defer cancel()
		v, err := sevenzip.Version(ctx, p)
		s.mu.Lock()
		if s.szGen == gen {
			s.sz = szStatus{path: p, version: v}
			if err != nil {
				s.sz.err = err.Error()
				slog.Warn("7z is not usable", "path", p, "err", err)
			} else {
				slog.Info("7z is usable", "path", p, "version", v)
			}
			s.szCancel = nil
		} else {
			slog.Debug("7z check superseded", "path", p)
		}
		s.mu.Unlock()
		s.invalidate()
	}()
}

// useSevenZip sets p as the 7z path, with the version its caller just
// checked (not saved: see save / update).
func (s *state) useSevenZip(p, version string) {
	slog.Info("7z path set", "path", p, "version", version)
	s.cfg.Integration.SevenZipPath = p
	s.mu.Lock()
	if s.szCancel != nil {
		s.szCancel()
		s.szCancel = nil
	}
	s.szGen++
	s.sz = szStatus{path: p, version: version}
	s.mu.Unlock()
}

// sevenZip is the status of the configured 7z path. Called on the UI
// goroutine (it reads cfg).
func (s *state) sevenZip() szStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sz.path != s.cfg.Integration.SevenZipPath {
		return szStatus{path: s.cfg.Integration.SevenZipPath} // never checked
	}
	return s.sz
}

func (s *state) sevenZipOK() bool { return s.sevenZip().version != "" }

// menuState is the status of the Explorer context menu.
func (s *state) menuState() winx.MenuState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.menu
}

// openMainSettings starts the main window on its settings page (or brings
// the running one there), for the settings file of this window.
func (s *state) openMainSettings() error {
	cmd := exec.Command(s.exe, "--settings", "--config", s.cfg.Path())
	if err := cmd.Start(); err != nil {
		slog.Error("cannot start the main window", "exe", s.exe, "err", err)
		return fmt.Errorf("%s %w", T("Could not open the settings:"), err)
	}
	slog.Info("main window started on the settings page", "pid", cmd.Process.Pid)
	return cmd.Process.Release()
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
	slog.Info("password added to the password book", "count", len(s.cfg.PasswordBook.Passwords)+1)
	s.update(func(c *config.Config) {
		if b := &c.PasswordBook; !slices.Contains(b.Passwords, pw) {
			b.Passwords = append(b.Passwords, pw)
		}
	})
}

// setMenu installs / removes the context menu in the background; done (may
// be nil) receives the error on the background goroutine.
func (s *state) setMenu(on bool, done func(error)) {
	s.background(func() {
		var err error
		if on {
			err = winx.InstallContextMenu(s.exe)
		} else {
			err = winx.UninstallContextMenu()
		}
		s.refreshMenu()
		if done != nil {
			done(err)
		}
	})
}

// setTheme switches the color theme; the window loop applies it in the next
// frame.
func (s *state) setTheme(t config.Theme) {
	slog.Info("theme changed", "theme", t)
	s.cfg.UI.Theme = t
	s.save()
	s.invalidate()
}

// setLogging turns the log file on or off and saves the choice. When the log
// file cannot be created, nothing changes.
func (s *state) setLogging(on bool) error {
	if err := logx.SetEnabled(on); err != nil {
		return err
	}
	s.update(func(c *config.Config) { c.Log.Enabled = on })
	return nil
}

// setLanguage switches the UI language, and re-registers the context menu so
// its labels follow.
func (s *state) setLanguage(code string) {
	slog.Info("language changed", "language", code)
	s.cfg.UI.Language = code
	s.save()
	i18n.Set(code)
	if s.menuState() == winx.MenuInstalled {
		s.setMenu(true, nil)
	}
	s.invalidate()
}
