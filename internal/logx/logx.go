// Package logx is the optional log file of the application, turned on and
// off in the settings (Config.Log.Enabled).
//
// The rest of the code logs through log/slog's default logger at the level
// that fits each message (Debug, Info, Warn, Error). While logging is off the
// default logger discards everything; while it is on, every level is written
// to <exe dir>/logs/<date>_<time>.log, one file per process, and fatal
// crashes (unrecovered panics) go to the same file.
//
// Log messages are English only and never contain passwords.
package logx

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

// DirName is the name of the log folder next to the executable.
const DirName = "logs"

var (
	mu   sync.Mutex
	file *os.File // the open log file, nil while logging is off
	path string   // this process's log file, once created; reused when turned on again
)

func init() {
	// off until the settings turn it on
	slog.SetDefault(slog.New(slog.DiscardHandler))
}

// Dir returns <exe dir>/logs.
func Dir() string {
	exe, err := os.Executable()
	if err != nil {
		return DirName
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return filepath.Join(filepath.Dir(exe), DirName)
}

// Enabled reports whether logging is on.
func Enabled() bool {
	mu.Lock()
	defer mu.Unlock()
	return file != nil
}

// SetEnabled turns logging on or off. Turning it on creates the log folder and
// this process's log file (named after the current date and time); turned on
// again later, the same file is appended to. On error logging stays off.
func SetEnabled(on bool) error {
	mu.Lock()
	defer mu.Unlock()
	if on == (file != nil) {
		return nil
	}
	if !on {
		slog.Info("logging turned off")
		slog.SetDefault(slog.New(slog.DiscardHandler))
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		file.Close()
		file = nil
		return nil
	}

	f, err := open()
	if err != nil {
		return err
	}
	file = f
	slog.SetDefault(slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelDebug})))
	// unrecovered panics and fatal runtime errors: the GUI has no console
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		slog.Warn("cannot send crash output to the log file", "err", err)
	}
	slog.Info("logging turned on", "file", f.Name(), "pid", os.Getpid())
	return nil
}

// open opens this process's log file: the one already created, or a new one
// named after the current date and time (with a suffix when another process
// started in the same second).
func open() (*os.File, error) {
	if path != "" {
		return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	}
	dir := Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	stamp := time.Now().Format("2006-01-02_15-04-05")
	for i := 1; ; i++ {
		name := stamp + ".log"
		if i > 1 {
			name = fmt.Sprintf("%s_%d.log", stamp, i)
		}
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) && i < 100 {
			continue
		}
		if err == nil {
			path = p
		}
		return f, err
	}
}
