package ui

import (
	"image"
	"image/color"
	"os"
	"path/filepath"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/sys/windows"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// Palette — a calm, low-contrast light theme with one accent colour.
var (
	colBg         = rgb(0xF6F7F9)
	colSurface    = rgb(0xFFFFFF)
	colRail       = rgb(0xEEF0F3)
	colBorder     = rgb(0xE2E5EA)
	colBorderHi   = rgb(0xC9CED6)
	colText       = rgb(0x1F2329)
	colMuted      = rgb(0x6B7280)
	colFaint      = rgb(0x9AA1AC)
	colAccent     = rgb(0x3A6FE0)
	colAccentHi   = rgb(0x2F5FCB)
	colAccentSoft = rgb(0xE9F0FD)
	colSuccess    = rgb(0x1E9A56)
	colSuccessBg  = rgb(0xE7F5EC)
	colWarn       = rgb(0xB7750C)
	colWarnBg     = rgb(0xFCF3E2)
	colDanger     = rgb(0xCF3F3F)
	colDangerBg   = rgb(0xFBEBEB)
	colScrim      = color.NRGBA{A: 0x55}
	colFolder     = rgb(0xE0A93B)
	colSubtle     = rgb(0xFAFBFC)
)

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xFF}
}

// Theme wraps material.Theme with our helpers.
type Theme struct {
	*material.Theme
}

func NewTheme() *Theme {
	th := material.NewTheme()
	faces, ok := loadFonts()
	if ok {
		th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces))
		th.Face = "Segoe UI, Microsoft YaHei UI"
	} else {
		th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	}
	th.Palette = material.Palette{Bg: colBg, Fg: colText, ContrastBg: colAccent, ContrastFg: colSurface}
	th.TextSize = 14
	return &Theme{th}
}

// loadFonts loads Microsoft YaHei (CJK) from the Windows font folder.
func loadFonts() ([]font.FontFace, bool) {
	win, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		win = `C:\Windows`
	}
	dir := filepath.Join(win, "Fonts")
	var faces []font.FontFace
	// Segoe UI for Latin text; Microsoft YaHei UI supplies CJK glyphs
	// through the shaper's font fallback.
	hasCJK := false
	for _, name := range []string{"segoeui.ttf", "seguisb.ttf", "segoeuib.ttf", "msyh.ttc", "msyhbd.ttc"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		fs, err := opentype.ParseCollection(b)
		if err != nil {
			continue
		}
		faces = append(faces, fs...)
		hasCJK = hasCJK || filepath.Ext(name) == ".ttc"
	}
	if !hasCJK {
		return nil, false
	}
	return append(faces, gofont.Collection()...), true
}

// ---- text helpers -------------------------------------------------------

func (t *Theme) Text(size unit.Sp, col color.NRGBA, s string) material.LabelStyle {
	l := material.Label(t.Theme, size, s)
	l.Color = col
	return l
}

func (t *Theme) Title(s string) material.LabelStyle {
	l := t.Text(20, colText, s)
	l.Font.Weight = font.SemiBold
	return l
}

func (t *Theme) Heading(s string) material.LabelStyle {
	l := t.Text(15, colText, s)
	l.Font.Weight = font.SemiBold
	return l
}

// Subheading titles one item inside a card that has its own Heading.
func (t *Theme) Subheading(s string) material.LabelStyle {
	l := t.Text(14, colText, s)
	l.Font.Weight = font.Medium
	return l
}

func (t *Theme) Body(s string) material.LabelStyle  { return t.Text(14, colText, s) }
func (t *Theme) Muted(s string) material.LabelStyle { return t.Text(13, colMuted, s) }
func (t *Theme) Small(s string) material.LabelStyle { return t.Text(12, colFaint, s) }

// ---- drawing helpers ----------------------------------------------------

func fillRRect(gtx C, size image.Point, r int, col color.NRGBA) {
	defer clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

// strokeRRect draws a border fully inside size. A stroke is centred on its
// path, so the path is inset by width/2; on the plain bounds the outer half
// would be clipped by the parent and the corners would look uneven.
func strokeRRect(gtx C, size image.Point, r int, width float32, col color.NRGBA) {
	h := width / 2
	p := rrectPath(gtx.Ops, h, h, float32(size.X)-h, float32(size.Y)-h, float32(r)-h)
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p, Width: width}.Op())
}

// rrectPath is a rounded rectangle with sub-pixel coordinates.
func rrectPath(ops *op.Ops, x0, y0, x1, y1, r float32) clip.PathSpec {
	r = max(0, min(r, (x1-x0)/2, (y1-y0)/2))
	const k = 0.4477 // 1 - 0.5523, cubic approximation of a quarter circle
	var p clip.Path
	p.Begin(ops)
	p.MoveTo(f32.Pt(x0+r, y0))
	p.LineTo(f32.Pt(x1-r, y0))
	p.CubeTo(f32.Pt(x1-r*k, y0), f32.Pt(x1, y0+r*k), f32.Pt(x1, y0+r))
	p.LineTo(f32.Pt(x1, y1-r))
	p.CubeTo(f32.Pt(x1, y1-r*k), f32.Pt(x1-r*k, y1), f32.Pt(x1-r, y1))
	p.LineTo(f32.Pt(x0+r, y1))
	p.CubeTo(f32.Pt(x0+r*k, y1), f32.Pt(x0, y1-r*k), f32.Pt(x0, y1-r))
	p.LineTo(f32.Pt(x0, y0+r))
	p.CubeTo(f32.Pt(x0, y0+r*k), f32.Pt(x0+r*k, y0), f32.Pt(x0+r, y0))
	p.Close()
	return p.End()
}

// surface draws a rounded box behind w.
func surface(gtx C, bg, border color.NRGBA, radius unit.Dp, pad layout.Inset, w layout.Widget) D {
	return layout.Background{}.Layout(gtx,
		func(gtx C) D {
			sz := gtx.Constraints.Min
			r := gtx.Dp(radius)
			fillRRect(gtx, sz, r, bg)
			if border.A != 0 {
				strokeRRect(gtx, sz, r, float32(gtx.Dp(1)), border)
			}
			return D{Size: sz}
		},
		func(gtx C) D { return pad.Layout(gtx, w) })
}

// Card is a white rounded panel with a hairline border.
func Card(gtx C, w layout.Widget) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return surface(gtx, colSurface, colBorder, 10, layout.UniformInset(18), func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return w(gtx)
	})
}

func vgap(dp unit.Dp) layout.FlexChild { return layout.Rigid(layout.Spacer{Height: dp}.Layout) }
func hgap(dp unit.Dp) layout.FlexChild { return layout.Rigid(layout.Spacer{Width: dp}.Layout) }

func dot(gtx C, col color.NRGBA, size unit.Dp) D {
	s := gtx.Dp(size)
	sz := image.Pt(s, s)
	defer clip.Ellipse{Max: sz}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
	return D{Size: sz}
}

func icon(gtx C, ic *widget.Icon, col color.NRGBA, size unit.Dp) D {
	s := gtx.Dp(size)
	gtx.Constraints = layout.Exact(image.Pt(s, s))
	return ic.Layout(gtx, col)
}

// centerV vertically centers rigid children in a horizontal flex.
func row(gtx C, children ...layout.FlexChild) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

func col(gtx C, children ...layout.FlexChild) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// offset shifts drawing by (x,y) pixels.
func offset(gtx C, x, y int) op.TransformStack {
	return op.Offset(image.Pt(x, y)).Push(gtx.Ops)
}
