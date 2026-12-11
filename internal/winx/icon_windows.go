//go:build windows

package winx

import (
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---- Window icons --------------------------------------------------------

var (
	gdi32                  = windows.NewLazySystemDLL("gdi32.dll")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap       = gdi32.NewProc("CreateBitmap")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procCreateIconIndirect = user32.NewProc("CreateIconIndirect")
	procDestroyIcon        = user32.NewProc("DestroyIcon")
	procGetDpiForWindow    = user32.NewProc("GetDpiForWindow")
	procGetSysMetrics      = user32.NewProc("GetSystemMetrics")
	procGetSysMetricsDpi   = user32.NewProc("GetSystemMetricsForDpi")
)

// SetWindowIcons sets the small (title bar, Alt+Tab) and the big (taskbar)
// icon of hwnd to images drawn by render at the exact pixel sizes for the
// window's current DPI, so Windows shows them without scaling.
//
// Gio only gives the window class one icon from the executable's resource,
// loaded once at the big size of the start-up DPI; Windows shrinks that one
// for the title bar, which blurs it. Call SetWindowIcons on the window
// thread, and again when the DPI of the window changes.
func SetWindowIcons(hwnd uintptr, render func(side int) image.Image) {
	if hwnd == 0 {
		return
	}
	const (
		smCXIcon   = 11
		smCXSmIcon = 49
		iconSmall  = 0
		iconBig    = 1
		wmSetIcon  = 0x0080
	)
	var dpi uintptr
	if procGetDpiForWindow.Find() == nil {
		dpi, _, _ = procGetDpiForWindow.Call(hwnd)
	}
	for _, it := range []struct{ which, metric uintptr }{
		{iconSmall, smCXSmIcon},
		{iconBig, smCXIcon},
	} {
		side := systemMetric(it.metric, dpi)
		if side <= 0 {
			continue
		}
		h := createIcon(render(side))
		if h == 0 {
			continue
		}
		// The previous icon of this kind, set by an earlier call (Gio uses the
		// class icon, not WM_SETICON): ours to destroy.
		if old, _, _ := procSendMessageW.Call(hwnd, wmSetIcon, it.which, h); old != 0 {
			procDestroyIcon.Call(old)
		}
	}
}

// systemMetric returns the metric for dpi, or for the process DPI when the
// per-DPI call is missing (before Windows 10 1607) or dpi is unknown.
func systemMetric(index, dpi uintptr) int {
	if dpi != 0 && procGetSysMetricsDpi.Find() == nil {
		r, _, _ := procGetSysMetricsDpi.Call(index, dpi)
		return int(int32(r))
	}
	r, _, _ := procGetSysMetrics.Call(index)
	return int(int32(r))
}

// BITMAPINFOHEADER
type bitmapInfoHeader struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
}

// ICONINFO
type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

// createIcon makes an icon of img: a 32-bit color bitmap whose alpha channel
// gives the shape (icons take straight, not premultiplied, alpha) and an
// all-zero mask, which Windows ignores when the color bitmap has alpha. The
// caller owns the handle; 0 on failure.
func createIcon(img image.Image) uintptr {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	const biRGB, dibRGBColors = 0, 0
	hdr := bitmapInfoHeader{
		width:       int32(w),
		height:      -int32(h), // top-down rows
		planes:      1,
		bitCount:    32,
		compression: biRGB,
	}
	hdr.size = uint32(unsafe.Sizeof(hdr))
	var bits unsafe.Pointer
	color, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&hdr)), dibRGBColors,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if color == 0 || bits == nil {
		return 0
	}
	defer procDeleteObject.Call(color)

	pix := unsafe.Slice((*byte)(bits), w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA() // premultiplied, 16 bit
			i := (y*w + x) * 4
			if a != 0 { // un-premultiply
				r, g, bl = r*0xffff/a, g*0xffff/a, bl*0xffff/a
			}
			pix[i+0] = byte(bl >> 8)
			pix[i+1] = byte(g >> 8)
			pix[i+2] = byte(r >> 8)
			pix[i+3] = byte(a >> 8)
		}
	}

	// Monochrome mask, rows padded to 16 bits; all zero (left to alpha).
	mask := make([]byte, (w+15)/16*2*h)
	hMask, _, _ := procCreateBitmap.Call(uintptr(w), uintptr(h), 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	if hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hMask)

	// CreateIconIndirect copies both bitmaps.
	ii := iconInfo{fIcon: 1, hbmMask: hMask, hbmColor: color}
	icon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return icon
}
