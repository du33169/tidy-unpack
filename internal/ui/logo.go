package ui

import (
	"image"
	"image/png"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"tidyunpack/assets/logo"
)

var brandImage = func() paint.ImageOp {
	img, err := png.Decode(strings.NewReader(logo.PNG))
	if err != nil {
		panic(err)
	}
	return paint.NewImageOp(img)
}()

func brandLogo(gtx C, size unit.Dp) D {
	side := gtx.Dp(size)
	gtx.Constraints = layout.Exact(gtx.Constraints.Constrain(image.Pt(side, side)))
	return widget.Image{Src: brandImage, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
}
