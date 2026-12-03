package ui

import (
	"image/color"
	"path/filepath"
	"runtime"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/winx"
)

const (
	homepageURL = appinfo.HomepageURL
	issuesURL   = appinfo.IssuesURL
)

// aboutDep is a third-party component from the generated license manifest
// (everything linked into the executable, see tools/genlicenses).
type aboutDep struct {
	licenseEntry
	open, lic widget.Clickable // project page / license text
}

type about struct {
	st                          *state
	host                        *modalHost
	icons                       widget.Clickable
	list                        widget.List
	deps                        []*aboutDep
	exeDir, cfgDir, sevenZip    widget.Clickable
	license, homepage, feedback widget.Clickable
	upd                         updateChecker
	build                       string // version · Go · os/arch
}

func newAbout(st *state, host *modalHost) *about {
	a := &about{st: st, host: host}
	a.upd.st = st
	a.list.Axis = layout.Vertical
	// a pseudo-version already names the commit of an untagged build
	parts := []string{Version}
	for _, e := range licenseManifest() {
		a.deps = append(a.deps, &aboutDep{licenseEntry: e})
	}
	host.afterClose(a.resetHover)
	a.build = strings.Join(append(parts, runtime.Version(), runtime.GOOS+"/"+runtime.GOARCH), " · ")
	return a
}

// resetHover clears the buttons' hover/press state after a dialog closed:
// the page was disabled meanwhile and never saw the pointer leave.
func (a *about) resetHover() {
	for _, c := range []*widget.Clickable{&a.exeDir, &a.cfgDir, &a.sevenZip, &a.license, &a.homepage, &a.feedback, &a.upd.btn, &a.icons} {
		*c = widget.Clickable{}
	}
	for _, d := range a.deps {
		d.open, d.lic = widget.Clickable{}, widget.Clickable{}
	}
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
	if a.license.Clicked(gtx) {
		a.host.showLicense(appName, "GNU GPL v3.0", appinfo.ID+".txt")
	}
	if a.icons.Clicked(gtx) {
		a.host.showLicense("Material Design icons", "Apache-2.0", "material-design-icons.txt")
	}
	if a.homepage.Clicked(gtx) {
		go winx.OpenURL(homepageURL)
	}
	if a.feedback.Clicked(gtx) {
		go winx.OpenURL(issuesURL)
	}
	a.upd.update(gtx)
	for _, d := range a.deps {
		if d.open.Clicked(gtx) {
			if d.Std {
				go winx.OpenURL("https://pkg.go.dev/std")
			} else {
				go winx.OpenURL("https://pkg.go.dev/" + d.Path)
			}
		}
		if d.lic.Clicked(gtx) {
			a.host.showLicense(d.Path, d.License, d.File)
		}
	}
}

func (a *about) Layout(gtx C, th *Theme) D {
	a.update(gtx)
	ver := a.st.sevenZip().version
	sections := []layout.Widget{
		// header
		func(gtx C) D {
			return row(gtx,
				layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 52) }),
				hgap(16),
				layout.Rigid(func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Title(appName).Layout),
						vgap(6),
						layout.Rigid(th.Body(T("Clean archive extraction powered by 7-Zip: no more nested wrapper folders.")).Layout),
					)
				}),
			)
		},
		// information
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				// the 7z.exe path is already shown in Settings; here only state
				// that 7-Zip is an external program, not bundled
				sz, szBadge := T("Not found"), ""
				if ver != "" {
					sz, szBadge = T("{{.App}} requires a locally installed 7-Zip to work", "App", appName), ver
				}
				// the settings file lives next to the program unless -config
				// moved it elsewhere
				exeDir, cfgDir := filepath.Dir(a.st.exe), filepath.Dir(a.st.cfg.Path())
				sameDir := strings.EqualFold(filepath.Clean(exeDir), filepath.Clean(cfgDir))
				return col(gtx,
					layout.Rigid(th.Heading(T("Information")).Layout),
					vgap(10),
					layout.Rigid(func(gtx C) D { return a.upd.row(gtx, th, a.build) }),
					layout.Rigid(func(gtx C) D {
						return kv(gtx, th, T("License"), "GNU GPL v3.0", "", action{&a.license, T("View license")})
					}),
					layout.Rigid(func(gtx C) D {
						return kv(gtx, th, T("Homepage"), strings.TrimPrefix(homepageURL, "https://"), "",
							action{&a.homepage, T("Open")}, action{&a.feedback, T("Feedback")})
					}),
					layout.Rigid(func(gtx C) D {
						return kv(gtx, th, T("Program folder"), exeDir, "", action{&a.exeDir, T("Open folder")})
					}),
					layout.Rigid(func(gtx C) D {
						if sameDir {
							return D{}
						}
						return kv(gtx, th, T("Settings file"), a.st.cfg.Path(), "", action{&a.cfgDir, T("Open folder")})
					}),
					layout.Rigid(func(gtx C) D { return kv(gtx, th, "7-Zip", sz, szBadge, action{&a.sevenZip, T("7-Zip website")}) }),
				)
			})
		},
		// open source
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				children := []layout.FlexChild{
					layout.Rigid(th.Heading(T("Open-source components")).Layout),
					vgap(4),
					layout.Rigid(th.Muted(T("{{.App}} is built with these libraries.", "App", appName)).Layout),
					vgap(8),
				}
				for _, d := range a.deps {
					children = append(children, layout.Rigid(func(gtx C) D { return depRow(gtx, th, d) }))
				}
				children = append(children,
					vgap(12),
					layout.Rigid(Divider),
					vgap(10),
					layout.Rigid(func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, th.Small(T("Icons: Material Design icons by Google")).Layout),
							hgap(8),
							layout.Rigid(func(gtx C) D { return th.Button(gtx, &a.icons, btnGhost, "Apache-2.0") }),
						)
					}),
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

type action struct {
	clk   *widget.Clickable
	label string
}

// kv is a "label  value  [badge]  [actions...]" line; long values are truncated.
func kv(gtx C, th *Theme, label, value, badge string, actions ...action) D {
	return kvStatus(gtx, th, label, value, badge, "", colMuted, false, actions...)
}

// kvStatus is kv with an optional colored status text before the actions,
// which are all disabled when busy is set.
func kvStatus(gtx C, th *Theme, label, value, badge, status string, statusCol color.NRGBA, busy bool, actions ...action) D {
	return layout.Inset{Top: 4, Bottom: 4}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Dp(110)
				gtx.Constraints.Max.X = gtx.Constraints.Min.X
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(th.Muted(label).Layout),
					layout.Rigid(func(gtx C) D {
						if badge == "" {
							return D{}
						}
						return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D { return th.Badge(gtx, badgeNew, badge) })
					}),
				)
			}),
			layout.Flexed(1, func(gtx C) D {
				l := th.Text(13, colText, value)
				l.MaxLines = 1
				l.Truncator = "…"
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if status == "" {
					return D{}
				}
				return layout.Inset{Left: 8}.Layout(gtx, th.Text(13, statusCol, status).Layout)
			}),
			layout.Rigid(func(gtx C) D {
				children := make([]layout.FlexChild, 0, len(actions)*2)
				for _, ac := range actions {
					children = append(children, hgap(8), layout.Rigid(func(gtx C) D {
						if busy {
							gtx = gtx.Disabled()
						}
						return th.Button(gtx, ac.clk, btnGhost, ac.label)
					}))
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
			}),
		)
	})
}

// depRow shows "module  version" (a link to its page) and a button that
// opens the license text.
func depRow(gtx C, th *Theme, d *aboutDep) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D { return depLink(gtx, th, d) }),
		hgap(8),
		layout.Rigid(func(gtx C) D { return th.Button(gtx, &d.lic, btnGhost, d.License) }),
	)
}

func depLink(gtx C, th *Theme, d *aboutDep) D {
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
						layout.Rigid(th.Text(13.5, colText, d.Path).Layout),
						hgap(8),
						layout.Flexed(1, func(gtx C) D {
							l := th.Small(strings.TrimPrefix(d.Version, "v"))
							l.MaxLines = 1
							return l.Layout(gtx)
						}),
					)
				})
			},
		)
	})
}
