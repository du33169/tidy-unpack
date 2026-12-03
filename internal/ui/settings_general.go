package ui

import (
	"context"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

// The "General" page: the language and theme, 7-Zip, the Explorer context
// menu and the behavior around an extraction.

// sevenZipTypingDelay: a path being typed is checked once the typing pauses.
const sevenZipTypingDelay = 400 * time.Millisecond

// setSevenZip saves p as the 7z path, typed or picked, and checks it.
func (s *settings) setSevenZip(p string, delay time.Duration) {
	s.detectErr = ""
	s.st.cfg.Integration.SevenZipPath = p
	s.st.save()
	s.st.check7z(p, delay)
}

// updateGeneral handles the general page and reports whether the behavior
// settings were changed. The others are saved by the calls that apply them
// (language, theme, 7-Zip path, context menu).
func (s *settings) updateGeneral(gtx C) (changed bool) {
	c := s.st.cfg
	if s.del.Update(gtx) {
		c.Behavior.DeleteArchiveAfterExtract = s.del.Value
		changed = true
	}
	if s.nested.Update(gtx) {
		c.Behavior.ExtractNestedArchives = s.nested.Value
		changed = true
	}
	// config may have been changed elsewhere (wizard / home "Detect")
	if c.Integration.SevenZipPath != s.pathSynced {
		s.path.SetText(c.Integration.SevenZipPath)
		s.pathSynced = c.Integration.SevenZipPath
	}
	for {
		ev, ok := s.path.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok && s.path.Text() != c.Integration.SevenZipPath {
			s.pathSynced = s.path.Text()
			s.setSevenZip(s.pathSynced, sevenZipTypingDelay)
		}
	}
	if s.lang.Update(gtx) {
		code := s.lang.Value
		if code == "system" {
			code = ""
		}
		s.st.setLanguage(code)
	}
	if s.theme.Update(gtx) {
		s.st.setTheme(config.Theme(s.theme.Value))
	}
	if s.browse.Clicked(gtx) {
		go func() {
			p, err := zenity.SelectFile(zenity.Title(T("Select 7z.exe")),
				zenity.FileFilters{{Name: "7z.exe", Patterns: []string{"7z.exe", "7za.exe", "7zz.exe"}, CaseFold: true}})
			if err == nil && p != "" {
				s.st.post(func() { s.setSevenZip(p, 0) })
			}
		}()
	}
	if s.detect.Clicked(gtx) && !s.detecting {
		s.detecting, s.detectErr = true, ""
		s.st.background(func() {
			d, ver, err := sevenzip.Find(context.Background())
			s.st.post(func() {
				s.detecting = false
				if err != nil {
					s.detectErr = err.Error() // the configured path stays
					return
				}
				s.st.useSevenZip(d.Path, ver)
				s.st.save()
			})
		})
	}
	if s.menu.Update(gtx) {
		s.menuErr = ""
		s.st.setMenu(s.menu.Value, func(err error) {
			if err != nil {
				s.st.post(func() { s.menuErr = err.Error() })
			}
		})
	}
	if !s.st.busy() {
		s.menu.Value = s.st.menuState() == winx.MenuInstalled
	}
	return changed
}

// themeChoices are the options of the theme setting, in display order.
var themeChoices = []struct {
	t     config.Theme
	label string
}{
	{config.ThemeSystem, M("System")},
	{config.ThemeLight, M("Light")},
	{config.ThemeDark, M("Dark")},
}

// interfaceCard: the language and the theme of the interface.
func (s *settings) interfaceCard(gtx C, th *Theme) D {
	return cardSections(gtx, th, "",
		func(gtx C) D {
			segs := []segment{{"system", T("System")}}
			for _, l := range i18n.Languages {
				segs = append(segs, segment{l.Code, l.Native})
			}
			return th.SegmentedRow(gtx, th.Heading(T("Language")).Layout, &s.lang, segs, "")
		},
		func(gtx C) D {
			segs := make([]segment, len(themeChoices))
			for i, c := range themeChoices {
				segs[i] = segment{string(c.t), T(c.label)}
			}
			return th.SegmentedRow(gtx, th.Heading(T("Theme")).Layout, &s.theme, segs, "")
		},
	)
}

// integrationCard: 7-Zip and the Explorer context menu.
func (s *settings) integrationCard(gtx C, th *Theme) D {
	return cardSections(gtx, th, T("Integration"),
		func(gtx C) D {
			sz := s.st.sevenZip()
			return col(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(th.Subheading("7-Zip").Layout),
						hgap(12),
						layout.Flexed(1, func(gtx C) D {
							var l material.LabelStyle
							switch {
							case sz.checking || s.detecting:
								l = th.Text(12.5, colMuted, T("Checking…"))
							case sz.version != "":
								l = th.Text(12.5, colSuccess, T("Ready · version {{.Version}}", "Version", sz.version))
							default:
								l = th.Text(12.5, colWarn, T("Not usable")+" · "+sz.err)
							}
							l.MaxLines = 1
							l.Truncator = "…"
							return l.Layout(gtx)
						}),
					)
				}),
				vgap(10),
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D { return th.Field(gtx, &s.path, T("Path of 7z.exe")) }),
						hgap(8),
						layout.Rigid(func(gtx C) D { return th.Button(gtx, &s.browse, btnSecondary, T("Browse…")) }),
						hgap(6),
						layout.Rigid(func(gtx C) D {
							if s.detecting {
								gtx = gtx.Disabled()
							}
							return th.Button(gtx, &s.detect, btnSecondary, T("Detect"))
						}),
					)
				}),
				layout.Rigid(func(gtx C) D {
					if s.detectErr == "" {
						return D{}
					}
					return layout.Inset{Top: 6}.Layout(gtx, th.Text(12, colDanger, s.detectErr).Layout)
				}),
			)
		},
		func(gtx C) D {
			outdated := s.st.menuState() == winx.MenuOutdated
			return col(gtx,
				layout.Rigid(func(gtx C) D {
					return row(gtx,
						layout.Flexed(1, th.Subheading(T("Explorer context menu")).Layout),
						hgap(12),
						layout.Rigid(func(gtx C) D {
							if s.st.busy() {
								gtx = gtx.Disabled()
							}
							return th.Switch(gtx, &s.menu)
						}),
					)
				}),
				vgap(4),
				layout.Rigid(func(gtx C) D {
					desc := th.Muted(T("Add {{.App}} actions to the right-click menu of archives", "App", appName))
					if !outdated {
						return desc.Layout(gtx)
					}
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(desc.Layout),
						layout.Rigid(th.Muted("  ·  ").Layout),
						layout.Flexed(1, th.Text(13, colAccent,
							T("Context menu currently points to an old location; turn it on to overwrite it automatically")).Layout),
					)
				}),
				layout.Rigid(func(gtx C) D {
					if s.menuErr == "" {
						return D{}
					}
					return layout.Inset{Top: 6}.Layout(gtx, th.Text(12, colDanger, s.menuErr).Layout)
				}),
			)
		},
	)
}

// behaviorCard: deleting the original archive and continuous extraction.
// Destination conflicts are always asked (see the conflict dialog).
func (s *settings) behaviorCard(gtx C, th *Theme) D {
	return cardSections(gtx, th, T("Behavior"),
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Subheading(T("Delete the original archive after extraction")).Layout),
						vgap(4),
						layout.Rigid(th.Muted(T("Moved to the Recycle Bin; all volumes of a split archive are deleted")).Layout),
					)
				}),
				hgap(12),
				layout.Rigid(func(gtx C) D { return th.Switch(gtx, &s.del) }),
			)
		},
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Subheading(T("Continuous extraction")).Layout),
						vgap(4),
						layout.Rigid(th.Muted(T("If the result is a single archive (e.g. the .tar of a .tar.gz), extract it again with the auto extraction rule.")).Layout),
						vgap(4),
						layout.Rigid(th.Muted(T("Formats: {{.List}}",
							"List", strings.Join(archive.NestedExtensions, " "))).Layout),
					)
				}),
				hgap(12),
				layout.Rigid(func(gtx C) D { return th.Switch(gtx, &s.nested) }),
			)
		},
	)
}
