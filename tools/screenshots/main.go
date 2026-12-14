// Command screenshots renders the README screenshots into assets/screenshots:
// the Extract tab of the main window and the "Preview and extract…" window,
// filled with made-up archives. The UI is drawn off screen (no window, no
// 7-Zip, no files read); the window frame and its shadow are drawn here.
//
//	go run ./tools/screenshots [-out assets/screenshots] [-scale 2]
package main

import (
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/ui"
)

func main() {
	out := flag.String("out", filepath.Join("assets", "screenshots"), "output directory")
	scale := flag.Float64("scale", 2, "pixels per dp")
	version := flag.String("version", "", "version shown in the sidebar (default: latest git tag)")
	frame := flag.Bool("frame", true, "draw the window frame and its shadow")
	flag.Parse()

	i18n.Set("en")
	ui.Version = *version
	if ui.Version == "" {
		ui.Version = gitVersion()
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}
	for _, s := range scenes {
		shot := s.shot
		shot.Scale, shot.TitleBar = float32(*scale), *frame
		img, err := ui.RenderShot(shot)
		if err != nil {
			fail(fmt.Errorf("%s: %w", s.name, err))
		}
		var res image.Image = img
		if *frame && shot.Scene != ui.ShotContextMenu { // the menu is a crop: no window
			res = withShadow(img, *scale)
		}
		path := filepath.Join(*out, s.name+".png")
		if err := writePNG(path, res); err != nil {
			fail(err)
		}
		fmt.Println(path)
	}
}

// ---- scenes ---------------------------------------------------------------

const downloads = `D:\Downloads\`

var scenes = []struct {
	name string
	shot ui.Shot
}{
	// Explorer, an archive right-clicked: classic menu with our submenu,
	// cropped close (812×390 px at 150 %, as the screenshot it copies)
	{"context-menu", ui.Shot{
		Scene:    ui.ShotContextMenu,
		Size:     image.Pt(541, 260),
		Archives: []ui.ShotArchive{{Path: downloads + "Holiday 2026.7z"}}, // as in the preview
	}},
	// The windows are smaller than their defaults (960×720, 880×640): the
	// text stays readable when the image is shown scaled down in the README.
	{"main-extract", ui.Shot{
		Scene: ui.ShotHome,        // idle: nothing added yet
		Size:  image.Pt(780, 560), // as tall as the preview: same height in the README
	}},
	{"preview-extract", ui.Shot{
		Scene: ui.ShotPreview,
		Size:  image.Pt(720, 560), // the result tree fits without a scroll bar
		Archives: []ui.ShotArchive{
			arc("Holiday 2026.7z", "",
				"Beach/DSC_1021.jpg", 6_204_118,
				"Beach/DSC_1022.jpg", 5_980_442,
				"Mountains/DSC_1107.jpg", 7_113_005,
				"Mountains/DSC_1110.jpg", 6_874_221,
				"itinerary.pdf", 412_880,
				"map.png", 1_208_334,
			),
		},
	}},
}

// arc is an archive in the downloads folder, with pairs of path and size as
// its entries (folders are implied) and the mode it is previewed with.
func arc(name string, mode config.Action, pairs ...any) ui.ShotArchive {
	a := ui.ShotArchive{Path: downloads + name, Mode: mode}
	for i := 0; i+1 < len(pairs); i += 2 {
		a.Entries = append(a.Entries, sevenzip.Entry{Path: pairs[i].(string), Size: int64(pairs[i+1].(int))})
	}
	return a
}

// gitVersion is the latest release tag without the "v", or "dev".
func gitVersion() string {
	b, err := exec.Command("git", "describe", "--tags", "--abbrev=0").Output()
	if err != nil {
		return "dev"
	}
	return strings.TrimPrefix(strings.TrimSpace(string(b)), "v")
}

// ---- frame shadow ---------------------------------------------------------

// withShadow puts img on a transparent canvas with a soft drop shadow, like
// a Windows 11 window.
func withShadow(img *image.RGBA, scale float64) *image.RGBA {
	blur := int(math.Round(14 * scale))
	dy := int(math.Round(6 * scale))
	margin := 2*blur + dy
	b := img.Bounds()
	w, h := b.Dx()+2*margin, b.Dy()+2*margin
	const strength = 0.30
	// the window's alpha, moved down, blurred
	a := make([]float64, w*h)
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			a[(y+margin+dy)*w+x+margin] = float64(img.RGBAAt(b.Min.X+x, b.Min.Y+y).A) / 255
		}
	}
	for range 3 { // three box blurs ≈ a gaussian
		boxBlur(a, w, h, blur/2)
	}
	res := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range a {
		res.Pix[i*4+3] = uint8(math.Round(255 * min(1, v*strength)))
	}
	draw.Draw(res, b.Add(image.Pt(margin, margin)), img, b.Min, draw.Over)
	return res
}

// boxBlur blurs a (w×h) in place with a box of radius r, horizontally then
// vertically.
func boxBlur(a []float64, w, h, r int) {
	if r < 1 {
		return
	}
	pass := func(n, count, stride, step int) {
		line := make([]float64, n)
		for c := 0; c < count; c++ {
			base := c * stride
			for i := range n {
				line[i] = a[base+i*step]
			}
			var sum float64
			for i := -r; i <= r; i++ {
				if i >= 0 && i < n {
					sum += line[i]
				}
			}
			for i := range n {
				a[base+i*step] = sum / float64(2*r+1)
				if j := i - r; j >= 0 {
					sum -= line[j]
				}
				if j := i + r + 1; j < n {
					sum += line[j]
				}
			}
		}
	}
	pass(w, h, w, 1) // rows
	pass(h, w, 1, w) // columns
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "screenshots:", err)
	os.Exit(1)
}
