package ui

import "testing"

func TestRasterizeBrand(t *testing.T) {
	for _, side := range []int{22, 33, 78, 512} {
		img := rasterizeBrand(side)
		if got := img.Bounds().Dx(); got != side || img.Bounds().Dy() != side {
			t.Fatalf("side %d: got %v", side, img.Bounds())
		}
		// The rounded-square background must cover the centre opaquely,
		// while the corners stay (mostly) transparent.
		if _, _, _, a := img.At(side/2, side/2).RGBA(); a != 0xffff {
			t.Errorf("side %d: centre alpha = %#x, want opaque", side, a)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a > 0x4000 {
			t.Errorf("side %d: corner alpha = %#x, want ~transparent", side, a)
		}
		// Stroke widths must scale with the target: at the lid's inner area
		// (viewBox ≈ 256,246, between the lid outline and the cross bar)
		// the blue background must show through, not white strokes.
		x, y := side*256/512, side*246/512
		if c := img.RGBAAt(x, y); !(c.B > 200 && c.R < 100 && c.G < 130) {
			t.Errorf("side %d: lid pixel (%d,%d) = %v, want brand blue", side, x, y, c)
		}
	}
}

// Stroke widths are scaled per draw; repeated draws must not compound.
func TestRasterizeBrandRepeatable(t *testing.T) {
	a := rasterizeBrand(64)
	rasterizeBrand(30)
	rasterizeBrand(200)
	b := rasterizeBrand(64)
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			t.Fatalf("rasterization changed between calls at byte %d", i)
		}
	}
}
