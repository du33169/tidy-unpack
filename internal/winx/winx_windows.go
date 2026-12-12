//go:build windows

// Package winx contains small Windows shell integrations that have no
// suitable library: recycle bin, Explorer file drop, opening URLs.
package winx

import (
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	user32            = windows.NewLazySystemDLL("user32.dll")
	procSHFileOpW     = shell32.NewProc("SHFileOperationW")
	procDragAccept    = shell32.NewProc("DragAcceptFiles")
	procDragQueryW    = shell32.NewProc("DragQueryFileW")
	procDragFinish    = shell32.NewProc("DragFinish")
	procSHChangeNotif = shell32.NewProc("SHChangeNotify")
	procSetWndLongW   = user32.NewProc("SetWindowLongPtrW")
	procCallWndProcW  = user32.NewProc("CallWindowProcW")
	procChangeMsgFilt = user32.NewProc("ChangeWindowMessageFilterEx")
)

// ---- Recycle bin ---------------------------------------------------------

// SHFILEOPSTRUCTW (natural alignment on 64-bit).
type shFileOpStruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

const (
	foDelete           = 0x0003
	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040
	fofNoErrorUI       = 0x0400
	fofWantNukeWarning = 0x4000
)

// recycleOwner is the window that owns the Shell's progress and
// confirmation dialogs of Recycle; 0 for none.
var recycleOwner atomic.Uintptr

// SetRecycleOwner sets the window that owns the dialogs of Recycle (0 for
// none). Each process has one window, set when it is created.
func SetRecycleOwner(hwnd uintptr) { recycleOwner.Store(hwnd) }

// Recycle moves the given files/directories to the recycle bin. The Shell
// shows its progress dialog for long deletions, and asks first when an item
// cannot be recycled and would be deleted permanently: a "no" returns an
// error and leaves that item in place.
func Recycle(paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	// pFrom: NUL-separated paths terminated by a double NUL.
	var buf []uint16
	for _, p := range paths {
		u, err := windows.UTF16FromString(p)
		if err != nil {
			return err
		}
		buf = append(buf, u...) // includes the terminating NUL
	}
	buf = append(buf, 0)
	op := shFileOpStruct{
		hwnd:  recycleOwner.Load(),
		wFunc: foDelete,
		pFrom: &buf[0],
		// no confirmations, except the one before deleting permanently
		// (WantNukeWarning overrides NoConfirmation for that one)
		fFlags: fofAllowUndo | fofNoConfirmation | fofWantNukeWarning | fofNoErrorUI,
	}
	slog.Debug("recycling", "paths", paths)
	r, _, _ := procSHFileOpW.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 {
		slog.Warn("recycling failed", "paths", paths, "code", r)
		return syscall.Errno(r)
	}
	if op.fAnyOperationsAborted != 0 {
		slog.Warn("recycling aborted", "paths", paths)
		return errors.New("delete operation aborted")
	}
	return nil
}

// NotifyAssocChanged tells Explorer to refresh associations / menus.
func NotifyAssocChanged() {
	const shcneAssocChanged = 0x08000000
	procSHChangeNotif.Call(shcneAssocChanged, 0, 0, 0)
}

// OpenURL opens a URL (or folder) with the shell.
func OpenURL(url string) error {
	err := windows.ShellExecute(0, windows.StringToUTF16Ptr("open"),
		windows.StringToUTF16Ptr(url), nil, nil, windows.SW_SHOWNORMAL)
	if err != nil {
		slog.Warn("cannot open", "target", url, "err", err)
	} else {
		slog.Debug("opened", "target", url)
	}
	return err
}

// SetHidden marks a path hidden (used for the staging directory).
func SetHidden(path string) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	if attrs, err := windows.GetFileAttributes(p); err == nil {
		windows.SetFileAttributes(p, attrs|windows.FILE_ATTRIBUTE_HIDDEN)
	}
}

// ---- Explorer file drop --------------------------------------------------
//
// Fallback when OLE drag and drop is unavailable (e.g. elevated process):
// the window procedure is subclassed to handle WM_DROPFILES. No hover events.

const (
	wmDropFiles  = 0x0233
	wmCopyData   = 0x004A
	wmCopyGlobal = 0x0049
	msgfltAllow  = 1
)

var gwlpWndProc = int32(-4)

type dropTarget struct {
	orig uintptr
	fn   func([]string)
}

var (
	dropMu      sync.Mutex
	dropTargets = map[uintptr]*dropTarget{}
	dropProc    = syscall.NewCallback(dropWndProc)
)

// EnableFileDrop makes hwnd accept files dragged from Explorer; fn is called
// on the window thread with the dropped paths.
func EnableFileDrop(hwnd uintptr, fn func([]string)) {
	if hwnd == 0 {
		return
	}
	dropMu.Lock()
	defer dropMu.Unlock()
	if t, ok := dropTargets[hwnd]; ok {
		t.fn = fn
		return
	}
	// Allow drops from a non-elevated Explorer into an elevated process.
	for _, m := range []uintptr{wmDropFiles, wmCopyData, wmCopyGlobal} {
		procChangeMsgFilt.Call(hwnd, m, msgfltAllow, 0)
	}
	procDragAccept.Call(hwnd, 1)
	t := &dropTarget{fn: fn}
	dropTargets[hwnd] = t
	t.orig, _, _ = procSetWndLongW.Call(hwnd, uintptr(gwlpWndProc), dropProc)
}

// DisableFileDrop forgets the window (call when it is destroyed).
func DisableFileDrop(hwnd uintptr) {
	dropMu.Lock()
	defer dropMu.Unlock()
	delete(dropTargets, hwnd)
}

func dropWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	dropMu.Lock()
	t := dropTargets[hwnd]
	dropMu.Unlock()
	if t == nil || t.orig == 0 {
		return 0
	}
	if msg == wmDropFiles {
		paths := hdropFiles(wParam)
		procDragFinish.Call(wParam)
		if t.fn != nil && len(paths) > 0 {
			t.fn(paths)
		}
		return 0
	}
	r, _, _ := procCallWndProcW.Call(t.orig, hwnd, msg, wParam, lParam)
	return r
}
