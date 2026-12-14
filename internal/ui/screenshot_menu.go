package ui

import (
	"image"
	"image/color"
	"math"
	"path/filepath"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/winx"
)

// ---- screenshot: the context menu -----------------------------------------
//
// An archive right-clicked in Explorer (details view) with the classic
// context menu of Windows 11 open on our submenu, cropped close. It copies a
// real screenshot taken at 150 % scaling: the measures below are pixels of
// that screenshot (refScale per dp). Only our entries come from the app
// (appinfo.Name, winx.MenuItems); the others are those Windows shows.

const refScale = 1.5 // pixels per dp of the screenshot the measures come from

var (
	cmRowBg     = rgb(0xCCE8FF) // the selected file
	cmRowBorder = rgb(0x000000)
	cmMenuBg    = rgb(0xF9F9F9)
	cmBorder    = rgb(0xE5E5E5)
	cmHover     = rgb(0xF0F0F0)
	cmText      = rgb(0x000000)
)

// cmEntry is an entry of the menu; "" is a separator.
type cmEntry struct {
	label  string
	icon   func(gtx C, r image.Rectangle) // drawn in the icon box of the row
	sub    bool                           // opens a submenu
	bold   bool                           // the default verb
	active bool                           // under the pointer
}

type menuShot struct {
	file string
	k    float32 // pixels per reference pixel
}

func shotMenuScene(s Shot) *menuShot {
	m := &menuShot{file: "Holiday 2026.7z"}
	if len(s.Archives) > 0 {
		m.file = filepath.Base(s.Archives[0].Path)
	}
	return m
}

// px converts reference pixels into pixels.
func (m *menuShot) px(v float32) int { return int(math.Round(float64(v * m.k))) }

// rect is a rectangle in reference pixels.
func (m *menuShot) rect(x0, y0, x1, y1 float32) image.Rectangle {
	return image.Rect(m.px(x0), m.px(y0), m.px(x1), m.px(y1))
}

func (m *menuShot) layout(gtx C, th *Theme) D {
	m.k = gtx.Metric.PxPerDp / refScale
	sz := gtx.Constraints.Max
	exFill(gtx, image.Rectangle{Max: sz}, rgb(0xFFFFFF))

	// the file, selected and focused; the row runs off the right edge
	row := m.rect(5, 12, 2000, 49)
	exFill(gtx, row, cmRowBorder)
	exFill(gtx, row.Inset(max(1, m.px(1))), cmRowBg)
	shotArchiveIcon(gtx, m.rect(11, 18.5, 35, 42.5))
	for _, c := range []struct {
		x float32
		s string
	}{{42, m.file}, {452, "10/14/2026 5:08 PM"}, {695, "Compressed Archive Folder"}} {
		m.label(gtx, th, m.rect(c.x, 15, 2000, 55), c.s, false) // Explorer sets it a bit low in the row

	}

	// the menu, running off the bottom edge
	menu := []cmEntry{
		{label: "Open", bold: true},
		{label: appinfo.Name, sub: true, active: true, icon: func(gtx C, r image.Rectangle) {
			exAt(gtx, r.Min, func(gtx C) D { return brandLogo(gtx, unit.Dp(float32(r.Dx())/gtx.Metric.PxPerDp)) })
		}},
		{label: "Open in new tab"},
		{label: "Open in new window"},
		{label: "Pin to Quick access"},
		{label: "Add to Favorites"},
		{},
		{label: "Extract All..."},
		{label: "7-Zip", sub: true},
		{label: "Pin to Start"},
		{label: "Scan with Microsoft Defender...", icon: shotShield},
		{label: "Give access to", sub: true},
		{label: "Copy as path"},
	}
	m.menu(gtx, th, 19, 39, 443, 44, menu)

	// our submenu, next to its entry (second row: 44 + 34)
	var sub []cmEntry
	for i, it := range winx.MenuItems {
		sub = append(sub, cmEntry{label: T(it.Label), active: i == 0})
	}
	m.menu(gtx, th, 437, 75, 789, 81, sub)

	// the pointer on "Smart extract"
	m.pointer(gtx, 628, 92)
	return D{Size: sz}
}

// pointer draws the standard arrow pointer (Windows, white with a black
// outline) with its tip at (x, y).
func (m *menuShot) pointer(gtx C, x, y float32) {
	u := m.k * refScale // the outline is in dp, as the cursor at 100 %
	o := f32.Pt(x*m.k, y*m.k)
	pts := []f32.Point{{X: 0, Y: 0}, {X: 0, Y: 17}, {X: 4, Y: 13.2}, {X: 6.8, Y: 19.6},
		{X: 9.4, Y: 18.5}, {X: 6.7, Y: 12.2}, {X: 12, Y: 12.2}}
	path := func() clip.PathSpec {
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(o.Add(pts[0].Mul(u)))
		for _, q := range pts[1:] {
			p.LineTo(o.Add(q.Mul(u)))
		}
		p.Close()
		return p.End()
	}
	paint.FillShape(gtx.Ops, rgb(0xFFFFFF), clip.Outline{Path: path()}.Op())
	paint.FillShape(gtx.Ops, rgb(0x000000), clip.Stroke{Path: path(), Width: u}.Op())
}

// Rows of a menu in reference pixels: pitch, height of the highlight, the
// slot of a separator.
const (
	cmPitch = 34
	cmRowH  = 33
	cmSepH  = 5
)

// menu draws a menu with its outer edges at x0, x1 and top at y0; its first
// row starts at first. The bottom follows the entries.
func (m *menuShot) menu(gtx C, th *Theme, x0, y0, x1, first float32, entries []cmEntry) {
	y1 := first
	for _, e := range entries {
		if e.label == "" {
			y1 += cmSepH
		} else {
			y1 += cmPitch
		}
	}
	y1 += first - y0 - 1 // padding as above, minus the gap of the last row
	box := m.rect(x0, y0, x1, y1)
	radius := m.px(6)
	m.shadow(gtx, box, radius)
	exRRect(gtx, box, radius, cmBorder)
	exRRect(gtx, box.Inset(m.px(2)), max(0, radius-m.px(2)), cmMenuBg)

	y := first
	for _, e := range entries {
		if e.label == "" {
			exFill(gtx, m.rect(x0+6, y-cmPitch+cmRowH+1, x1-6, y-cmPitch+cmRowH+2), cmBorder)
			y += cmSepH
			continue
		}
		if e.active {
			exRRect(gtx, m.rect(x0+6, y, x1-6, y+cmRowH), m.px(4), cmHover)
		}
		if e.icon != nil {
			e.icon(gtx, m.rect(x0+15, y+4.5, x0+39, y+28.5))
		}
		m.label(gtx, th, m.rect(x0+54, y, x1-30, y+cmRowH), e.label, e.bold)
		if e.sub {
			m.chevron(gtx, x1-23.5, y+cmRowH/2)
		}
		y += cmPitch
	}
}

// shadow draws the soft shadow of a menu: faint at the sides, darker below.
func (m *menuShot) shadow(gtx C, box image.Rectangle, radius int) {
	// Few layers: each must darken by a step the 8-bit target keeps.
	base := image.Rect(box.Min.X+m.px(15), box.Min.Y+m.px(14), box.Max.X-m.px(15), box.Max.Y+m.px(6))
	const layers = 9
	for i := layers; i >= 1; i-- {
		d := m.px(float32(i) * 20 / layers)
		exRRect(gtx, base.Inset(-d), radius+d, color.NRGBA{A: 7})
	}
}

// chevron draws the arrow of a submenu centred at (x, y).
func (m *menuShot) chevron(gtx C, x, y float32) {
	k := m.k
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt((x-2)*k, (y-4.5)*k))
	p.LineTo(f32.Pt((x+2)*k, y*k))
	p.LineTo(f32.Pt((x-2)*k, (y+4.5)*k))
	paint.FillShape(gtx.Ops, cmText, clip.Stroke{Path: p.End(), Width: 1.3 * k}.Op())
}

// label draws one line of Segoe UI 9 pt in r, from its left edge, centred
// vertically; it is cut at the right edge of r.
func (m *menuShot) label(gtx C, th *Theme, r image.Rectangle, s string, bold bool) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	// the line box has a little more room below the glyphs than above: down
	// half a pixel to match the text of the screenshot
	defer exOffset(gtx, r.Min.Add(image.Pt(0, m.px(0.5)))).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	l := th.Text(unit.Sp(20/refScale), cmText, s) // 20 px in the screenshot
	l.MaxLines = 1
	l.Alignment = text.Start
	if bold {
		l.Font.Weight = font.Bold
	}
	layout.W.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = 0
		gtx.Constraints.Max.X = 1 << 16 // no wrapping or ellipsis: the clip cuts
		return l.Layout(gtx)
	})
}

// shotArchiveIcon draws a compressed folder: a yellow folder with a zipper.
func shotArchiveIcon(gtx C, r image.Rectangle) {
	u := float32(r.Dx()) / 24
	at := func(x0, y0, x1, y1 float32) image.Rectangle {
		return image.Rect(r.Min.X+int(x0*u), r.Min.Y+int(y0*u), r.Min.X+int(math.Ceil(float64(x1*u))), r.Min.Y+int(math.Ceil(float64(y1*u))))
	}
	exRRect(gtx, at(1, 3, 10, 7), int(u), rgb(0xE0A82E))  // tab
	exRRect(gtx, at(1, 5, 23, 21), int(u), rgb(0xE8B640)) // back
	exRRect(gtx, at(1, 7, 23, 21), int(u), rgb(0xFAD165)) // front
	exFill(gtx, at(10.5, 7, 13.5, 21), rgb(0xA0A0A0))     // zipper tape
	for y := float32(7); y < 20; y += 2.5 {               // teeth
		exFill(gtx, at(11, y, 13, y+1.2), rgb(0x5E5E5E))
	}
}

// shotShield draws a generic two-tone security shield in r.
func shotShield(gtx C, r image.Rectangle) {
	u := float32(r.Dx()) / 24
	o := f32.Pt(float32(r.Min.X), float32(r.Min.Y))
	pt := func(x, y float32) f32.Point { return o.Add(f32.Pt(x*u, y*u)) }
	half := func(side float32, col color.NRGBA) { // side: -1 left, +1 right
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(pt(12, 1.5))
		p.LineTo(pt(12+side*9.5, 4.5))
		p.LineTo(pt(12+side*9.5, 11))
		p.QuadTo(pt(12+side*9, 19), pt(12, 23))
		p.Close()
		paint.FillShape(gtx.Ops, col, clip.Outline{Path: p.End()}.Op())
	}
	half(-1, rgb(0x1B62C9))
	half(1, rgb(0x3A92EA))
}

// ---- small drawing helpers --------------------------------------------------

func exFill(gtx C, r image.Rectangle, col color.NRGBA) {
	defer clip.Rect(r).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

func exRRect(gtx C, r image.Rectangle, radius int, col color.NRGBA) {
	defer clip.UniformRRect(r, radius).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

func exOffset(gtx C, p image.Point) interface{ Pop() } {
	return offset(gtx, p.X, p.Y)
}

// exAt draws w with its top left corner at p.
func exAt(gtx C, p image.Point, w layout.Widget) {
	defer exOffset(gtx, p).Pop()
	gtx.Constraints = layout.Constraints{Max: gtx.Constraints.Max}
	w(gtx)
}
