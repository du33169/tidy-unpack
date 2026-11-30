package ui

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/config"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

const downloadURL = "https://www.7-zip.org/download.html"

// wizard: step 0 = locate 7-Zip, step 1 = context menu.
type wizard struct {
	st      *state
	step    int
	found   string // detection source (English, translate with T)
	path    widget.Editor
	errMsg  string
	menuErr string
	menu    widget.Bool
	working bool

	browse, detect, download, next, finish, back widget.Clickable
	onDone                                       func()
}

func newWizard(st *state, onDone func()) *wizard {
	w := &wizard{st: st, onDone: onDone}
	w.path.SingleLine = true
	w.menu.Value = true
	d, ok := sevenzip.Detect() // quick: PATH, registry, two file checks
	w.applyDetection(d, ok)
	return w
}

// needsWizard reports whether 7-Zip is not configured / not usable.
func needsWizard(st *state) bool { return !st.sevenZipOK() }

// applyDetection runs on the UI goroutine.
func (w *wizard) applyDetection(d sevenzip.Detection, ok bool) {
	if ok {
		w.st.cfg.Integration.SevenZipPath = d.Path
		w.found, w.errMsg = d.Source, ""
		w.path.SetText(d.Path)
		w.st.refreshWith(d.Path)
		if w.st.sevenZipOK() {
			w.step = 1 // found: go straight to the next step
			return
		}
	}
	w.found = ""
	w.errMsg = T("7-Zip was not found in PATH, the registry or the default install location.")
}

func (w *wizard) Layout(gtx C, th *Theme) D {
	if w.detect.Clicked(gtx) && !w.working {
		w.working = true
		w.st.background(func() {
			d, ok := sevenzip.Detect()
			w.st.post(func() { w.working = false; w.applyDetection(d, ok) })
		})
	}
	if w.download.Clicked(gtx) {
		go winx.OpenURL(downloadURL)
	}
	if w.browse.Clicked(gtx) {
		go func() {
			p, err := zenity.SelectFile(zenity.Title(T("Select 7z.exe")),
				zenity.FileFilters{{Name: "7z.exe", Patterns: []string{"7z.exe", "7za.exe", "7zz.exe"}, CaseFold: true}})
			if err == nil && p != "" {
				w.st.post(func() { w.path.SetText(p) })
			}
		}()
	}
	if w.next.Clicked(gtx) && !w.working {
		p := w.path.Text()
		w.working = true
		w.st.background(func() {
			_, err := sevenzip.Version(p)
			w.st.refreshWith(p)
			w.st.post(func() {
				w.working = false
				if err != nil {
					w.errMsg = T("Not a usable 7z executable:") + " " + err.Error()
					return
				}
				w.st.cfg.Integration.SevenZipPath = p
				w.found, w.errMsg = M("selected manually"), ""
				w.step = 1
			})
		})
	}
	if w.back.Clicked(gtx) {
		w.step = 0
	}
	if w.finish.Clicked(gtx) && !w.working {
		// the wizard also runs in task windows: save only the 7-Zip path
		p := w.st.cfg.Integration.SevenZipPath
		w.st.update(func(c *config.Config) { c.Integration.SevenZipPath = p })
		if !w.menu.Value {
			w.onDone()
		} else {
			w.working = true
			w.menuErr = ""
			w.st.setMenu(true, func(err error) {
				w.st.post(func() {
					w.working = false
					if err != nil {
						w.menuErr = T("Could not add the context menu:") + " " + err.Error()
						return
					}
					w.onDone()
				})
			})
		}
	}
	return w.layout(gtx, th)
}

func (w *wizard) layout(gtx C, th *Theme) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(540))
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(24).Layout(gtx, func(gtx C) D {
			return col(gtx,
				layout.Rigid(func(gtx C) D {
					return row(gtx,
						layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 26) }),
						hgap(10),
						layout.Rigid(th.Title(T("Welcome to {{.App}}", "App", appName)).Layout),
					)
				}),
				vgap(6),
				layout.Rigid(th.Muted(T("Two quick steps and you are ready.")).Layout),
				vgap(18),
				layout.Rigid(func(gtx C) D { return w.steps(gtx, th) }),
				vgap(14),
				layout.Rigid(func(gtx C) D {
					return Card(gtx, func(gtx C) D {
						if w.working {
							gtx = gtx.Disabled()
						}
						if w.step == 0 {
							return w.step0(gtx, th)
						}
						return w.step1(gtx, th)
					})
				}),
			)
		})
	})
}

func (w *wizard) steps(gtx C, th *Theme) D {
	item := func(n int, label string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			c, fg := colBorderHi, colMuted
			if w.step == n {
				c, fg = colAccent, colText
			} else if w.step > n {
				c = colSuccess
			}
			return row(gtx,
				layout.Rigid(func(gtx C) D { return dot(gtx, c, 8) }),
				hgap(8),
				layout.Rigid(func(gtx C) D {
					l := th.Text(13, fg, label)
					if w.step == n {
						l.Font.Weight = font.Medium
					}
					return l.Layout(gtx)
				}),
			)
		})
	}
	return row(gtx, item(0, T("1  Locate 7-Zip")), hgap(24), item(1, T("2  Context menu")))
}

func (w *wizard) step0(gtx C, th *Theme) D {
	return col(gtx,
		layout.Rigid(th.Heading(T("7-Zip not found")).Layout),
		vgap(6),
		layout.Rigid(th.Muted(w.errMsg+" "+T("Point to 7z.exe, or install 7-Zip first.")).Layout),
		vgap(14),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D { return th.Field(gtx, &w.path, `C:\Program Files\7-Zip\7z.exe`) }),
				hgap(8),
				layout.Rigid(func(gtx C) D { return th.Button(gtx, &w.browse, btnSecondary, T("Browse…")) }),
			)
		}),
		vgap(18),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return th.Button(gtx, &w.download, btnGhost, T("Download 7-Zip")) }),
				layout.Rigid(func(gtx C) D { return th.Button(gtx, &w.detect, btnGhost, T("Detect again")) }),
				layout.Flexed(1, layout.Spacer{}.Layout),
				layout.Rigid(func(gtx C) D {
					if w.path.Len() == 0 {
						gtx = gtx.Disabled()
					}
					return th.Button(gtx, &w.next, btnPrimary, T("Next"))
				}),
			)
		}),
	)
}

func (w *wizard) step1(gtx C, th *Theme) D {
	ver, _, _ := w.st.status()
	return col(gtx,
		layout.Rigid(func(gtx C) D { return th.Status(gtx, true, T("7-Zip {{.Version}} found", "Version", ver)) }),
		vgap(4),
		layout.Rigid(th.Small(w.st.cfg.Integration.SevenZipPath+"  ·  "+T("Source: {{.Source}}", "Source", T(w.found))).Layout),
		vgap(16),
		layout.Rigid(Divider),
		vgap(16),
		layout.Rigid(func(gtx C) D {
			return th.SwitchRow(gtx, &w.menu, T("Add to the Explorer context menu"),
				T("Auto extract / Interactive extract… (on Windows 11 under \"Show more options\")"))
		}),
		layout.Rigid(func(gtx C) D {
			if w.menuErr == "" {
				return D{}
			}
			return layout.Inset{Top: 10}.Layout(gtx, th.Text(12.5, colDanger, w.menuErr).Layout)
		}),
		vgap(20),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return th.Button(gtx, &w.back, btnGhost, T("Use another 7-Zip")) }),
				layout.Flexed(1, layout.Spacer{}.Layout),
				layout.Rigid(func(gtx C) D {
					label := T("Finish")
					if w.working {
						label = T("Working…")
					}
					return th.Button(gtx, &w.finish, btnPrimary, label)
				}),
			)
		}),
	)
}
