//go:build windows

package winx

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ---- Light / dark mode ---------------------------------------------------

const personalizeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

var (
	dwmapi                 = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttrib = dwmapi.NewProc("DwmSetWindowAttribute")
	procGetActiveWindow    = user32.NewProc("GetActiveWindow")
	procSendMessageW       = user32.NewProc("SendMessageW")
)

// AppsUseDarkTheme reports whether Windows is set to the dark mode for apps
// (Settings › Personalization › Colors). Light when unknown (before Windows 10).
func AppsUseDarkTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

// WatchAppsTheme calls fn, on a goroutine of its own, with the new mode each
// time the app mode of Windows changes. It watches for the process lifetime.
func WatchAppsTheme(fn func(dark bool)) {
	go func() {
		k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.NOTIFY|registry.QUERY_VALUE)
		if err != nil {
			return
		}
		defer k.Close()
		last := AppsUseDarkTheme()
		for {
			// blocks until a value of the key is set
			if err := windows.RegNotifyChangeKeyValue(windows.Handle(k), false,
				windows.REG_NOTIFY_CHANGE_LAST_SET, 0, false); err != nil {
				return
			}
			if d := AppsUseDarkTheme(); d != last {
				last = d
				fn(d)
			}
		}
	}()
}

// SetDarkTitleBar switches the title bar of hwnd to the dark (or light)
// colors. Without effect before Windows 10 1809. It does not need the window
// thread: it only sets an attribute of the window in DWM. An already painted
// title bar keeps its colors until it is painted again, see RepaintTitleBar.
func SetDarkTitleBar(hwnd uintptr, dark bool) {
	if hwnd == 0 || procDwmSetWindowAttrib.Find() != nil {
		return
	}
	const (
		dwmwaUseImmersiveDarkMode    = 20 // Windows 10 20H1 and later
		dwmwaUseImmersiveDarkModeOld = 19 // Windows 10 1809 – 1909
	)
	var v int32
	if dark {
		v = 1
	}
	r, _, _ := procDwmSetWindowAttrib.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
	if r != 0 {
		procDwmSetWindowAttrib.Call(hwnd, dwmwaUseImmersiveDarkModeOld, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
	}
}

// RepaintTitleBar paints the title bar of hwnd again, in the colors set by
// SetDarkTitleBar. Windows 10 paints it only when the activation changes
// (SWP_FRAMECHANGED or RedrawWindow keep the old colors), so the activation
// is toggled with WM_NCACTIVATE and set back. Call it on the window thread:
// the messages go straight to the window procedure.
func RepaintTitleBar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	const wmNCActivate = 0x0086
	fg, _, _ := procGetActiveWindow.Call()
	active := uintptr(0)
	if fg == hwnd {
		active = 1
	}
	procSendMessageW.Call(hwnd, wmNCActivate, active^1, 0)
	procSendMessageW.Call(hwnd, wmNCActivate, active, 0)
}
