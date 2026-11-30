//go:build windows

package config

import (
	"errors"
	"runtime"

	"golang.org/x/sys/windows"

	"tidyunpack/internal/appinfo"
)

// lockTimeout bounds the wait for another instance's read or write, which
// takes milliseconds; past it the file is used without the lock.
const lockTimeout = 5000 // ms

// lock serializes reading and writing the settings file at path between
// processes (the main window and task windows) with a named mutex, and
// returns the unlock function.
func lock(path string) (unlock func()) {
	name, err := windows.UTF16PtrFromString(`Local\` + appinfo.ID + "-config-" + Key(path))
	if err != nil {
		return func() {}
	}
	// a mutex is owned by the thread that waits for it, and released by it
	runtime.LockOSThread()
	h, err := windows.CreateMutex(nil, false, name)
	if h == 0 || err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		runtime.UnlockOSThread()
		return func() {}
	}
	// abandoned: the owner died, the file is still whole (written by rename)
	if ev, _ := windows.WaitForSingleObject(h, lockTimeout); ev != windows.WAIT_OBJECT_0 && ev != windows.WAIT_ABANDONED {
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
		return func() {}
	}
	return func() {
		windows.ReleaseMutex(h)
		windows.CloseHandle(h)
		runtime.UnlockOSThread()
	}
}
