package ui

import (
	"image"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"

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

	"tidyunpack/internal/config"
	"tidyunpack/internal/winx"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// palette is a calm, low-contrast color scheme with one accent color.
type palette struct {
	bg, surface, rail, border, borderHi     color.NRGBA
	text, muted, faint                      color.NRGBA
	accent, accentHi, accentSoft, onAccent  color.NRGBA
	success, successBg, warn, warnBg        color.NRGBA
	danger, dangerBg, scrim, folder, subtle color.NRGBA
	hover, navHover, disabledBg             color.NRGBA
}

var lightPalette = palette{
	bg:         rgb(0xF6F7F9),
	surface:    rgb(0xFFFFFF),
	rail:       rgb(0xEEF0F3),
	border:     rgb(0xE2E5EA),
	borderHi:   rgb(0xC9CED6),
	text:       rgb(0x1F2329),
	muted:      rgb(0x6B7280),
	faint:      rgb(0x9AA1AC),
	accent:     rgb(0x3A6FE0),
	accentHi:   rgb(0x2F5FCB),
	accentSoft: rgb(0xE9F0FD),
	onAccent:   rgb(0xFFFFFF),
	success:    rgb(0x1E9A56),
	successBg:  rgb(0xE7F5EC),
	warn:       rgb(0xB7750C),
	warnBg:     rgb(0xFCF3E2),
	danger:     rgb(0xCF3F3F),
	dangerBg:   rgb(0xFBEBEB),
	scrim:      color.NRGBA{A: 0x55},
	folder:     rgb(0xE0A93B),
	subtle:     rgb(0xFAFBFC),
	hover:      rgb(0xF2F4F7),
	navHover:   rgb(0xE5E8EC),
	disabledBg: rgb(0xD5DAE2),
}

// darkPalette mirrors lightPalette: the rail is darker than the page, the
// cards lighter; the soft tints become dim versions of their color.
var darkPalette = palette{
	bg:         rgb(0x1B1D21),
	surface:    rgb(0x25282D),
	rail:       rgb(0x151719),
	border:     rgb(0x33373D),
	borderHi:   rgb(0x4A4F57),
	text:       rgb(0xE6E8EB),
	muted:      rgb(0xA1A7B0),
	faint:      rgb(0x6E757F),
	accent:     rgb(0x5B8DEF),
	accentHi:   rgb(0x7AA3F3),
	accentSoft: rgb(0x22324F),
	onAccent:   rgb(0xFFFFFF),
	success:    rgb(0x3DBE78),
	successBg:  rgb(0x183526),
	warn:       rgb(0xE3A63F),
	warnBg:     rgb(0x3A2F18),
	danger:     rgb(0xEF6B6B),
	dangerBg:   rgb(0x3E2123),
	scrim:      color.NRGBA{A: 0x99},
	folder:     rgb(0xE0A93B),
	subtle:     rgb(0x202327),
	hover:      rgb(0x2E3238),
	navHover:   rgb(0x1F2226),
	disabledBg: rgb(0x3A3F46),
}

// The colors of the current palette, set by applyPalette. A process has a
// single window, so they are global.
var (
	colBg, colSurface, colRail, colBorder, colBorderHi color.NRGBA
	colText, colMuted, colFaint                        color.NRGBA
	colAccent, colAccentHi, colAccentSoft, colOnAccent color.NRGBA
	colSuccess, colSuccessBg, colWarn, colWarnBg       color.NRGBA
	colDanger, colDangerBg, colScrim, colFolder        color.NRGBA
	colSubtle, colHover, colNavHover, colDisabledBg    color.NRGBA
)

func init() { applyPalette(&lightPalette) }

func applyPalette(p *palette) {
	colBg, colSurface, colRail, colBorder, colBorderHi = p.bg, p.surface, p.rail, p.border, p.borderHi
	colText, colMuted, colFaint = p.text, p.muted, p.faint
	colAccent, colAccentHi, colAccentSoft, colOnAccent = p.accent, p.accentHi, p.accentSoft, p.onAccent
	colSuccess, colSuccessBg, colWarn, colWarnBg = p.success, p.successBg, p.warn, p.warnBg
	colDanger, colDangerBg, colScrim, colFolder = p.danger, p.dangerBg, p.scrim, p.folder
	colSubtle, colHover, colNavHover, colDisabledBg = p.subtle, p.hover, p.navHover, p.disabledBg
}

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xFF}
}

// Theme wraps material.Theme with our helpers.
type Theme struct {
	*material.Theme
	dark bool // the dark palette is applied
	room popupRoom
}

// systemDark is the app mode of Windows, kept up to date by watchSystemTheme.
var systemDark atomic.Bool

// watchSystemTheme follows the app mode of Windows; inv redraws the window,
// which then applies the mode when the theme follows the system.
func watchSystemTheme(inv func()) {
	systemDark.Store(winx.AppsUseDarkTheme())
	winx.WatchAppsTheme(func(dark bool) {
		systemDark.Store(dark)
		inv()
	})
}

// isDark resolves a theme setting to the palette it uses.
func isDark(t config.Theme) bool {
	switch t {
	case config.ThemeLight:
		return false
	case config.ThemeDark:
		return true
	}
	return systemDark.Load()
}

// NewTheme returns a theme with the light palette; the window loop applies
// the theme setting (see sync).
func NewTheme() *Theme {
	th := material.NewTheme()
	faces, ok := loadFonts()
	if ok {
		th.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces))
		th.Face = "Segoe UI, Microsoft YaHei UI"
	} else {
		th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	}
	th.TextSize = 14
	res := &Theme{Theme: th}
	res.setDark(false)
	return res
}

// sync applies the palette of setting t and reports whether it changed.
func (t *Theme) sync(setting config.Theme) bool {
	dark := isDark(setting)
	if dark == t.dark {
		return false
	}
	t.setDark(dark)
	return true
}

func (t *Theme) setDark(dark bool) {
	t.dark = dark
	if dark {
		applyPalette(&darkPalette)
	} else {
		applyPalette(&lightPalette)
	}
	t.Palette = material.Palette{Bg: colBg, Fg: colText, ContrastBg: colAccent, ContrastFg: colOnAccent}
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
			slog.Debug("font not loaded", "font", name, "err", err)
			continue
		}
		fs, err := opentype.ParseCollection(b)
		if err != nil {
			slog.Warn("font cannot be parsed", "font", name, "err", err)
			continue
		}
		faces = append(faces, fs...)
		hasCJK = hasCJK || filepath.Ext(name) == ".ttc"
	}
	if !hasCJK {
		slog.Warn("Microsoft YaHei not found, using the built-in Go fonts", "dir", dir)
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
