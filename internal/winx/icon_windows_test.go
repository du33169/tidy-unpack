//go:build windows

package winx

import (
	"image"
	"image/color"
	"testing"
	"unsafe"
)

var (
	procGetIconInfo = user32.NewProc("GetIconInfo")
	procGetObjectW  = gdi32.NewProc("GetObjectW")
	procGetDIBits   = gdi32.NewProc("GetDIBits")
	procGetDC       = user32.NewProc("GetDC")
	procReleaseDC   = user32.NewProc("ReleaseDC")
)

// BITMAP
type bitmap struct {
	typ        int32
	width      int32
	height     int32
	widthBytes int32
	planes     uint16
	bitsPixel  uint16
	bits       uintptr
}

func TestCreateIcon(t *testing.T) {
	const side = 20
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	// Opaque brand blue at (1,1), half-transparent white at (2,2)
	// (premultiplied: 0x80 alpha → 0x80 per channel), transparent elsewhere.
	img.SetRGBA(1, 1, color.RGBA{0x24, 0x55, 0xeb, 0xff})
	img.SetRGBA(2, 2, color.RGBA{0x80, 0x80, 0x80, 0x80})

	icon := createIcon(img)
	if icon == 0 {
		t.Fatal("createIcon failed")
	}
	defer procDestroyIcon.Call(icon)

	var ii iconInfo
	if r, _, err := procGetIconInfo.Call(icon, uintptr(unsafe.Pointer(&ii))); r == 0 {
		t.Fatalf("GetIconInfo: %v", err)
	}
	defer procDeleteObject.Call(ii.hbmColor)
	defer procDeleteObject.Call(ii.hbmMask)
	if ii.fIcon == 0 {
		t.Error("not an icon")
	}

	var bm bitmap
	procGetObjectW.Call(ii.hbmColor, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if bm.width != side || bm.height != side || bm.bitsPixel != 32 {
		t.Fatalf("color bitmap %dx%d@%d, want %dx%d@32", bm.width, bm.height, bm.bitsPixel, side, side)
	}

	hdr := bitmapInfoHeader{width: side, height: -side, planes: 1, bitCount: 32}
	hdr.size = uint32(unsafe.Sizeof(hdr))
	pix := make([]byte, side*side*4)
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	if r, _, err := procGetDIBits.Call(dc, ii.hbmColor, 0, side,
		uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&hdr)), 0); r == 0 {
		t.Fatalf("GetDIBits: %v", err)
	}
	at := func(x, y int) [4]byte { // B, G, R, A
		i := (y*side + x) * 4
		return [4]byte{pix[i], pix[i+1], pix[i+2], pix[i+3]}
	}
	if got, want := at(1, 1), [4]byte{0xeb, 0x55, 0x24, 0xff}; got != want {
		t.Errorf("opaque pixel BGRA = %x, want %x", got, want)
	}
	if got, want := at(2, 2), [4]byte{0xff, 0xff, 0xff, 0x80}; got != want {
		t.Errorf("translucent pixel BGRA = %x, want straight alpha %x", got, want)
	}
	if got := at(0, 0); got[3] != 0 {
		t.Errorf("transparent pixel alpha = %#x", got[3])
	}
}
