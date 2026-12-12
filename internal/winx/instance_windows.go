//go:build windows

package winx

import (
	"errors"
	"hash/fnv"
	"log/slog"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"tidyunpack/internal/appinfo"
)

// ---- single main window ----------------------------------------------------
//
// The main window runs once per settings file. A second start asks the first
// one to come to the front (with a registered message broadcast to the
// top-level windows) and exits.

var (
	procRegisterWinMsg = user32.NewProc("RegisterWindowMessageW")
	procPostMessageW   = user32.NewProc("PostMessageW")
	procAllowSetFg     = user32.NewProc("AllowSetForegroundWindow")
)

const (
	hwndBroadcast = 0xffff
	asfwAny       = 0xffffffff // ASFW_ANY: any process may take the foreground
)

// activateMsg is the message the main window receives on a second start:
// wParam != 0 asks for the settings page, lParam is the settings file's key.
var activateMsg = sync.OnceValue(func() uintptr {
	name, _ := windows.UTF16PtrFromString(appinfo.ID + "-activate")
	m, _, _ := procRegisterWinMsg.Call(uintptr(unsafe.Pointer(name)))
	return m
})

func keyHash(key string) uintptr {
	h := fnv.New32a()
	h.Write([]byte(key))
	return uintptr(h.Sum32())
}

// mainMutex marks the main window of a settings file; held until exit.
var mainMutex windows.Handle

// ClaimMain makes this process the main window for the settings file key
// (config.Key). If another process already is, it is asked to come to the
// front, on the settings page with settings, and ClaimMain returns false.
func ClaimMain(key string, settings bool) bool {
	name, err := windows.UTF16PtrFromString(`Local\` + appinfo.ID + "-main-" + key)
	if err != nil {
		return true
	}
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		var wp uintptr
		if settings {
			wp = 1
		}
		// we were started by the user: let the main window take the foreground
		procAllowSetFg.Call(asfwAny)
		procPostMessageW.Call(hwndBroadcast, activateMsg(), wp, keyHash(key))
		slog.Info("main window already running, asked it to come to the front", "settings", settings)
		return false
	}
	if h != 0 {
		mainMutex = h
	} else {
		slog.Warn("cannot create the main window mutex, running without it", "err", err)
	}
	return true // also when the mutex could not be made: run without it
}

type activateTarget struct {
	orig uintptr
	key  uintptr
	fn   func(settings bool)
}

var (
	activateMu      sync.Mutex
	activateTargets = map[uintptr]*activateTarget{}
	activateProc    = syscall.NewCallback(activateWndProc)
)

// OnActivate calls fn on the window thread when another start of the main
// window for the settings file key asks hwnd to come to the front. fn must
// not block. The window stays subclassed until it is destroyed (the main
// window lives as long as the process).
func OnActivate(hwnd uintptr, key string, fn func(settings bool)) {
	msg := activateMsg()
	if hwnd == 0 || msg == 0 {
		return
	}
	activateMu.Lock()
	defer activateMu.Unlock()
	if _, ok := activateTargets[hwnd]; ok {
		return
	}
	// also from a non-elevated start into an elevated main window
	procChangeMsgFilt.Call(hwnd, msg, msgfltAllow, 0)
	t := &activateTarget{key: keyHash(key), fn: fn}
	activateTargets[hwnd] = t
	t.orig, _, _ = procSetWndLongW.Call(hwnd, uintptr(gwlpWndProc), activateProc)
}

func activateWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activateMu.Lock()
	t := activateTargets[hwnd]
	activateMu.Unlock()
	if t == nil || t.orig == 0 {
		return 0
	}
	if msg == activateMsg() && lParam == t.key {
		t.fn(wParam != 0)
		return 0
	}
	r, _, _ := procCallWndProcW.Call(t.orig, hwnd, msg, wParam, lParam)
	return r
}
