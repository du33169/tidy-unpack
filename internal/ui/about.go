package ui

import (
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/text"
	"gioui.org/widget"

	"tidyunpack/internal/winx"
)

// licenses of the modules linked into the exe (checked against each
// module's LICENSE file); versions come from the build info at run time.
var moduleLicenses = map[string]string{
	"gioui.org":                        "Unlicense OR MIT",
	"gioui.org/shader":                 "Unlicense OR MIT",
	"github.com/BurntSushi/toml":       "MIT",
	"github.com/go-text/typesetting":   "Unlicense OR BSD-3-Clause",
	"github.com/ncruces/zenity":        "MIT",
	"github.com/nicksnyder/go-i18n/v2": "MIT",
	"golang.org/x/exp/shiny":           "BSD-3-Clause",
	"golang.org/x/image":               "BSD-3-Clause",
	"golang.org/x/net":                 "BSD-3-Clause",
	"golang.org/x/sys":                 "BSD-3-Clause",
	"golang.org/x/text":                "BSD-3-Clause",
}

type aboutDep struct {
	path, version, license string
	open                   widget.Clickable
}

type about struct {
	st                       *state
	list                     widget.List
	deps                     []*aboutDep
	exeDir, cfgDir, sevenZip widget.Clickable
}

func newAbout(st *state) *about {
	a := &about{st: st}
	a.list.Axis = layout.Vertical
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, m := range bi.Deps {
			if m.Replace != nil {
				m = m.Replace
			}
			a.deps = append(a.deps, &aboutDep{path: m.Path, version: m.Version, license: moduleLicenses[m.Path]})
		}
	}
	return a
}

func (a *about) update(gtx C) {
	if a.exeDir.Clicked(gtx) {
		go winx.OpenURL(filepath.Dir(a.st.exe))
	}
	if a.cfgDir.Clicked(gtx) {
		go winx.OpenURL(filepath.Dir(a.st.cfg.Path()))
	}
	if a.sevenZip.Clicked(gtx) {
		go winx.OpenURL(downloadURL)
	}
	for _, d := range a.deps {
		if d.open.Clicked(gtx) {
			go winx.OpenURL("https://pkg.go.dev/" + d.path)
		}
	}
}

func (a *about) Layout(gtx C, th *Theme) D {
	a.update(gtx)
	ver, _, _ := a.st.status()
	sections := []layout.Widget{
		// header
		func(gtx C) D {
			return row(gtx,
				layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 52) }),
				hgap(16),
				layout.Rigid(func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Title(appName).Layout),
						vgap(2),
						layout.Rigid(th.Muted(T("Version {{.Version}}", "Version", Version)+" · "+runtime.Version()+" · "+runtime.GOARCH).Layout),
						vgap(6),
						layout.Rigid(th.Body(T("Clean archive extraction powered by 7-Zip: no more nested wrapper folders.")).Layout),
					)
				}),
			)
		},
		// this installation
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				sz := T("Not found")
				if ver != "" {
					sz = ver + " · " + a.st.cfg.SevenZipPath
				}
				return col(gtx,
					layout.Rigid(th.Heading(T("This installation")).Layout),
					vgap(10),
					layout.Rigid(func(gtx C) D { return kv(gtx, th, T("Program"), a.st.exe, &a.exeDir, T("Open folder")) }),
					layout.Rigid(func(gtx C) D { return kv(gtx, th, T("Settings file"), a.st.cfg.Path(), &a.cfgDir, T("Open folder")) }),
					layout.Rigid(func(gtx C) D { return kv(gtx, th, "7-Zip", sz, &a.sevenZip, T("7-Zip website")) }),
				)
			})
		},
		// open source
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				children := []layout.FlexChild{
					layout.Rigid(th.Heading(T("Open-source components")).Layout),
					vgap(4),
					layout.Rigid(th.Muted(T("Tidy Unpack is built with these libraries. Click one to see its page and full license.")).Layout),
					vgap(8),
				}
				for _, d := range a.deps {
					d := d
					children = append(children, layout.Rigid(func(gtx C) D { return depRow(gtx, th, d) }))
				}
				children = append(children,
					vgap(12),
					layout.Rigid(Divider),
					vgap(10),
					layout.Rigid(th.Small(T("7-Zip (GNU LGPL, © Igor Pavlov) is called as an external program and is not bundled.")).Layout),
					vgap(4),
					layout.Rigid(th.Small(T("Icons: Material Design icons by Google (Apache-2.0), via golang.org/x/exp/shiny.")).Layout),
				)
				return col(gtx, children...)
			})
		},
	}
	return th.list(gtx, &a.list, len(sections), func(gtx C, i int) D {
		in := layout.Inset{Left: 28, Right: 28, Bottom: 14}
		if i == 0 {
			in.Top, in.Bottom = 28, 22
		}
		return in.Layout(gtx, sections[i])
	})
}

// kv is a "label  value  [action]" line; long values are shortened in the middle.
func kv(gtx C, th *Theme, label, value string, clk *widget.Clickable, action string) D {
	return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Dp(110)
				gtx.Constraints.Max.X = gtx.Constraints.Min.X
				return th.Muted(label).Layout(gtx)
			}),
			layout.Flexed(1, func(gtx C) D {
				l := th.Text(13, colText, value)
				l.MaxLines = 1
				l.Truncator = "…"
				return l.Layout(gtx)
			}),
			hgap(8),
			layout.Rigid(func(gtx C) D { return th.Button(gtx, clk, btnGhost, action) }),
		)
	})
}

func depRow(gtx C, th *Theme, d *aboutDep) D {
	return d.open.Layout(gtx, func(gtx C) D {
		return layout.Background{}.Layout(gtx,
			func(gtx C) D {
				sz := gtx.Constraints.Min
				if d.open.Hovered() {
					fillRRect(gtx, sz, gtx.Dp(6), colSubtle)
				}
				defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
				pointer.CursorPointer.Add(gtx.Ops)
				return D{Size: sz}
			},
			func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(th.Text(13.5, colText, d.path).Layout),
						hgap(8),
						layout.Flexed(1, func(gtx C) D {
							l := th.Small(strings.TrimPrefix(d.version, "v"))
							l.MaxLines = 1
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							l := th.Text(12.5, colMuted, d.license)
							l.Alignment = text.End
							return l.Layout(gtx)
						}),
					)
				})
			},
		)
	})
}
