package ui

import (
	"image"
	"strings"
	"sync"

	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"

	"tidyunpack/assets/logo"
)

var brandIcon = func() *oksvg.SvgIcon {
	icon, err := oksvg.ReadIconStream(strings.NewReader(logo.SVG), oksvg.StrictErrorMode)
	if err != nil {
		panic(err)
	}
	return icon
}()

// brandCache holds the logo rasterized per pixel side. Only a handful of
// sizes are ever used, and layout runs on a single goroutine.
var brandCache = map[int]paint.ImageOp{}

// brandMu guards brandIcon, whose target and stroke widths rasterizeBrand
// changes while drawing: layout and the window thread (window icons) both draw.
var brandMu sync.Mutex

// rasterizeBrand renders the SVG logo into a side×side RGBA image.
func rasterizeBrand(side int) *image.RGBA {
	brandMu.Lock()
	defer brandMu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	brandIcon.SetTarget(0, 0, float64(side), float64(side))
	// SetTarget scales the geometry but not stroke widths, which oksvg
	// applies in output pixels; scale them for this draw, then restore.
	scale := float64(side) / brandIcon.ViewBox.W
	widths := make([]float64, len(brandIcon.SVGPaths))
	for i := range brandIcon.SVGPaths {
		p := &brandIcon.SVGPaths[i]
		widths[i] = p.LineWidth
		p.LineWidth *= scale
	}
	defer func() {
		for i := range brandIcon.SVGPaths {
			brandIcon.SVGPaths[i].LineWidth = widths[i]
		}
	}()
	scanner := rasterx.NewScannerGV(side, side, img, img.Bounds())
	brandIcon.Draw(rasterx.NewDasher(side, side, scanner), 1)
	return img
}

func brandImage(side int) paint.ImageOp {
	op, ok := brandCache[side]
	if !ok {
		op = paint.NewImageOp(rasterizeBrand(side))
		brandCache[side] = op
	}
	return op
}

func brandLogo(gtx C, size unit.Dp) D {
	side := gtx.Dp(size)
	if side < 1 {
		side = 1
	}
	gtx.Constraints = layout.Exact(gtx.Constraints.Constrain(image.Pt(side, side)))
	side = min(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)
	// Rasterized at the device pixel size and drawn 1:1, so no resampling blur.
	return widget.Image{
		Src:      brandImage(side),
		Fit:      widget.Contain,
		Position: layout.Center,
		Scale:    1 / gtx.Metric.PxPerDp,
	}.Layout(gtx)
}
