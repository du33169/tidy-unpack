//go:build windows

package winx

// OLE drop target. Unlike WM_DROPFILES it reports when a drag enters and
// leaves the window, so the UI can show a hover state. Gio has no support for
// either, and no Go library provides a standalone IDropTarget, so it is a
// minimal COM object built by hand: one vtable of syscall callbacks.

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32             = windows.NewLazySystemDLL("ole32.dll")
	procOleInitialize = ole32.NewProc("OleInitialize")
	procRegisterDrag  = ole32.NewProc("RegisterDragDrop")
	procRevokeDrag    = ole32.NewProc("RevokeDragDrop")
	procReleaseStg    = ole32.NewProc("ReleaseStgMedium")
)

// DropHandler receives drag events on the window thread. It must not block
// on the UI goroutine.
type DropHandler struct {
	// Enter is called when files are dragged over the window; returning false
	// rejects them (the cursor shows "not allowed").
	Enter func(files []string) bool
	Leave func()
	Drop  func(files []string)
}

type oleDropTarget struct {
	vtbl   *dropTargetVtbl
	refs   int32
	h      DropHandler
	accept bool
}

type dropTargetVtbl struct {
	QueryInterface, AddRef, Release, DragEnter, DragOver, DragLeave, Drop uintptr
}

var (
	oleMu      sync.Mutex
	oleTargets = map[uintptr]*oleDropTarget{} // keeps the objects alive
	oleVtbl    = &dropTargetVtbl{
		QueryInterface: syscall.NewCallback(dtQueryInterface),
		AddRef:         syscall.NewCallback(dtAddRef),
		Release:        syscall.NewCallback(dtRelease),
		DragEnter:      syscall.NewCallback(dtDragEnter),
		DragOver:       syscall.NewCallback(dtDragOver),
		DragLeave:      syscall.NewCallback(dtDragLeave),
		Drop:           syscall.NewCallback(dtDrop),
	}
	iidIUnknown    = windows.GUID{Data1: 0x00000000, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDropTarget = windows.GUID{Data1: 0x00000122, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

const (
	sOK           = 0
	eNoInterface  = 0x80004002
	dropEffNone   = 0
	dropEffCopy   = 1
	cfHDrop       = 15
	dvAspectCont  = 1
	tymedHGlobal  = 1
	rpcChangeMode = 0x80010106
)

// RegisterDropTarget registers an OLE drop target for hwnd. It MUST be called
// on the thread that owns the window (Gio: app.Window.Run). It returns false
// when OLE drag and drop is unavailable; use EnableFileDrop then.
func RegisterDropTarget(hwnd uintptr, h DropHandler) bool {
	if r, _, _ := procOleInitialize.Call(0); r != sOK && r != 1 /* S_FALSE */ {
		return false
	}
	t := &oleDropTarget{vtbl: oleVtbl, refs: 1, h: h}
	if r, _, _ := procRegisterDrag.Call(hwnd, uintptr(unsafe.Pointer(t))); r != sOK {
		return false
	}
	oleMu.Lock()
	oleTargets[hwnd] = t
	oleMu.Unlock()
	return true
}

// RevokeDropTarget undoes RegisterDropTarget (window thread).
func RevokeDropTarget(hwnd uintptr) {
	oleMu.Lock()
	_, ok := oleTargets[hwnd]
	delete(oleTargets, hwnd)
	oleMu.Unlock()
	if ok {
		procRevokeDrag.Call(hwnd)
	}
}

func dtQueryInterface(this *oleDropTarget, riid *windows.GUID, ppv *uintptr) uintptr {
	if *riid == iidIUnknown || *riid == iidIDropTarget {
		*ppv = uintptr(unsafe.Pointer(this))
		this.refs++
		return sOK
	}
	*ppv = 0
	return eNoInterface
}

func dtAddRef(this *oleDropTarget) uintptr  { this.refs++; return uintptr(this.refs) }
func dtRelease(this *oleDropTarget) uintptr { this.refs--; return uintptr(this.refs) }

func dtDragEnter(this *oleDropTarget, obj *comObject, keyState, pt uintptr, effect *uint32) uintptr {
	files := dataObjectFiles(obj)
	this.accept = len(files) > 0 && this.h.Enter != nil && this.h.Enter(files)
	*effect = this.effect()
	return sOK
}

func dtDragOver(this *oleDropTarget, keyState, pt uintptr, effect *uint32) uintptr {
	*effect = this.effect()
	return sOK
}

func dtDragLeave(this *oleDropTarget) uintptr {
	if this.h.Leave != nil {
		this.h.Leave()
	}
	return sOK
}

func dtDrop(this *oleDropTarget, obj *comObject, keyState, pt uintptr, effect *uint32) uintptr {
	*effect = this.effect()
	if this.h.Leave != nil {
		this.h.Leave()
	}
	if this.accept && this.h.Drop != nil {
		if files := dataObjectFiles(obj); len(files) > 0 {
			this.h.Drop(files)
		}
	}
	this.accept = false
	return sOK
}

func (t *oleDropTarget) effect() uint32 {
	if t.accept {
		return dropEffCopy
	}
	return dropEffNone
}

type formatEtc struct {
	cfFormat uint16
	ptd      uintptr
	aspect   uint32
	lindex   int32
	tymed    uint32
}

type stgMedium struct {
	tymed   uint32
	handle  uintptr
	release uintptr
}

// dataObjectFiles reads CF_HDROP from an IDataObject.
// comObject is the memory layout of any COM interface pointer.
type comObject struct{ vtbl *[4]uintptr }

func dataObjectFiles(obj *comObject) []string {
	if obj == nil {
		return nil
	}
	getData := obj.vtbl[3] // IUnknown (3 methods), then IDataObject::GetData
	fe := formatEtc{cfFormat: cfHDrop, aspect: dvAspectCont, lindex: -1, tymed: tymedHGlobal}
	var med stgMedium
	if r, _, _ := syscall.SyscallN(getData, uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(&fe)), uintptr(unsafe.Pointer(&med))); r != sOK {
		return nil
	}
	defer procReleaseStg.Call(uintptr(unsafe.Pointer(&med)))
	return hdropFiles(med.handle)
}

func hdropFiles(hdrop uintptr) []string {
	n, _, _ := procDragQueryW.Call(hdrop, 0xFFFFFFFF, 0, 0)
	paths := make([]string, 0, n)
	for i := uintptr(0); i < n; i++ {
		l, _, _ := procDragQueryW.Call(hdrop, i, 0, 0)
		buf := make([]uint16, l+1)
		procDragQueryW.Call(hdrop, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
		paths = append(paths, windows.UTF16ToString(buf))
	}
	return paths
}
