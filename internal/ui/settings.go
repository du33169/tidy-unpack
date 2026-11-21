package ui

import (
	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

type settings struct {
	st *state

	lang           widget.Enum
	path           widget.Editor
	browse, detect widget.Clickable
	policy         widget.Enum
	shapes         [4]widget.Enum
	shown          [4]widget.Enum // read-only display of the effective action
	conflict       widget.Enum
	del            widget.Bool
	menu           widget.Bool
	menuErr        string
	list           widget.List
	pathSynced     string
}

var policyChoices = []struct {
	p           config.Policy
	label, desc string
}{
	{config.PolicyAuto, M("Auto"), M("Single file or single folder: drop extra wrappers. Nested folders: keep only the top content folder. Multiple items: put them in a folder named after the archive.")},
	{config.PolicyKeepArchive, M("Always keep the archive-name folder"), M("Everything goes into a folder named after the archive; content is kept as is")},
	{config.PolicyFlatten, M("Always flatten"), M("Drop every single-folder wrapper; content goes straight into the destination")},
	{config.PolicyAsk, M("Always ask"), M("Show the content tree every time and choose which levels to keep")},
	{config.PolicyCustom, M("Per content type"), M("Configure the four content types below")},
}

var shapeInfo = []struct {
	s           config.Shape
	title, hint string
}{
	{config.ShapeSingleFile, M("Content is a single file"), "x.zip → file.txt"},
	{config.ShapeSingleDir, M("Content is a single folder"), "x.zip → A/{…}"},
	{config.ShapeNested, M("Content is nested folders"), "x.zip → A/B/…/{…}"},
	{config.ShapeMultiple, M("Content is multiple files or folders"), "x.zip → {a, b, C/}"},
}

var conflictSettingChoices = []struct {
	c           config.Conflict
	label, desc string
}{
	{config.ConflictAsk, M("Ask"), M("Let me choose on each conflict")},
	{config.ConflictRename, M("Rename automatically"), M("Name the new item \"name (1)\"")},
	{config.ConflictOverwrite, M("Merge and overwrite"), M("Files with the same name are replaced")},
	{config.ConflictSkip, M("Merge and skip"), M("Existing files are kept")},
	{config.ConflictReplace, M("Delete the old one and update"), M("The existing item goes to the Recycle Bin")},
}

func newSettings(st *state) *settings {
	s := &settings{st: st}
	s.list.Axis = layout.Vertical
	s.path.SingleLine = true
	s.load()
	return s
}

// load copies config values into widgets.
func (s *settings) load() {
	c := s.st.cfg
	s.lang.Value = c.Language
	if s.lang.Value == "" {
		s.lang.Value = "system"
	}
	s.path.SetText(c.SevenZipPath)
	s.pathSynced = c.SevenZipPath
	s.policy.Value = string(c.Policy)
	for i, si := range shapeInfo {
		s.shapes[i].Value = string(*c.ShapeAction(si.s))
	}
	s.conflict.Value = string(c.Conflict)
	s.del.Value = c.DeleteOriginal
}

func (s *settings) setSevenZip(p string) {
	s.st.cfg.SevenZipPath = p
	s.st.save()
	s.st.refresh()
}

func (s *settings) update(gtx C) {
	c := s.st.cfg
	changed := false
	// config may have been changed elsewhere (wizard / home "Detect")
	if c.SevenZipPath != s.pathSynced {
		s.path.SetText(c.SevenZipPath)
		s.pathSynced = c.SevenZipPath
	}
	for {
		ev, ok := s.path.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok && s.path.Text() != c.SevenZipPath {
			s.pathSynced = s.path.Text()
			s.setSevenZip(s.pathSynced)
		}
	}
	if s.lang.Update(gtx) {
		code := s.lang.Value
		if code == "system" {
			code = ""
		}
		s.st.setLanguage(code)
	}
	if s.browse.Clicked(gtx) {
		go func() {
			p, err := zenity.SelectFile(zenity.Title(T("Select 7z.exe")),
				zenity.FileFilters{{Name: "7z.exe", Patterns: []string{"7z.exe", "7za.exe", "7zz.exe"}, CaseFold: true}})
			if err == nil && p != "" {
				s.st.post(func() { s.setSevenZip(p) })
			}
		}()
	}
	if s.detect.Clicked(gtx) {
		s.st.background(func() {
			if d, ok := sevenzip.Detect(); ok {
				s.st.post(func() { s.setSevenZip(d.Path) })
			}
		})
	}
	if s.policy.Update(gtx) {
		c.Policy = config.Policy(s.policy.Value)
		changed = true
	}
	for i, si := range shapeInfo {
		if s.shapes[i].Update(gtx) {
			*c.ShapeAction(si.s) = config.Action(s.shapes[i].Value)
			changed = true
		}
	}
	if s.conflict.Update(gtx) {
		c.Conflict = config.Conflict(s.conflict.Value)
		changed = true
	}
	if s.del.Update(gtx) {
		c.DeleteOriginal = s.del.Value
		changed = true
	}
	if s.menu.Update(gtx) {
		s.menuErr = ""
		s.st.setMenu(s.menu.Value, func(err error) {
			if err != nil {
				s.st.post(func() { s.menuErr = err.Error() })
			}
		})
	}
	if _, _, menu := s.st.status(); !s.st.busy() {
		s.menu.Value = menu == winx.MenuInstalled
	}
	if changed {
		s.st.save()
	}
}

func (s *settings) Layout(gtx C, th *Theme) D {
	s.update(gtx)
	custom := s.policy.Value == string(config.PolicyCustom)

	sections := []layout.Widget{
		func(gtx C) D {
			return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx C) D {
				return col(gtx,
					layout.Rigid(th.Title(T("Settings")).Layout),
					vgap(4),
					layout.Rigid(th.Muted(T("Changes are saved automatically.")).Layout),
				)
			})
		},
		// language
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				segs := []segment{{"system", T("System")}}
				for _, l := range i18n.Languages {
					segs = append(segs, segment{l.Code, l.Native})
				}
				return row(gtx,
					layout.Flexed(1, th.Heading(T("Language")).Layout),
					layout.Rigid(func(gtx C) D { return th.Segmented(gtx, &s.lang, segs) }),
				)
			})
		},
		// 7-Zip
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				ver, szErr, _ := s.st.status()
				return col(gtx,
					layout.Rigid(th.Heading("7-Zip").Layout),
					vgap(12),
					layout.Rigid(func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx C) D { return th.Field(gtx, &s.path, T("Path of 7z.exe")) }),
							hgap(8),
							layout.Rigid(func(gtx C) D { return th.Button(gtx, &s.browse, btnSecondary, T("Browse…")) }),
							hgap(6),
							layout.Rigid(func(gtx C) D { return th.Button(gtx, &s.detect, btnSecondary, T("Detect")) }),
						)
					}),
					vgap(10),
					layout.Rigid(func(gtx C) D {
						if ver != "" {
							return th.Text(12.5, colSuccess, T("Ready · version {{.Version}}", "Version", ver)).Layout(gtx)
						}
						return th.Text(12.5, colWarn, T("Not usable")+" · "+szErr).Layout(gtx)
					}),
				)
			})
		},
		// global policy
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				children := []layout.FlexChild{
					layout.Rigid(th.Heading(T("Extraction strategy")).Layout),
					vgap(8),
				}
				for _, p := range policyChoices {
					p := p
					children = append(children, layout.Rigid(func(gtx C) D {
						return th.Radio(gtx, &s.policy, string(p.p), T(p.label), T(p.desc))
					}))
				}
				return col(gtx, children...)
			})
		},
		// per shape
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				desc := T("Used when the strategy is \"Per content type\".")
				if !custom {
					desc = T("Decided by the current strategy; the effective choice is shown.")
				}
				children := []layout.FlexChild{
					layout.Rigid(th.Heading(T("Per content type")).Layout),
					vgap(4),
					layout.Rigid(th.Small(desc).Layout),
				}
				for i, si := range shapeInfo {
					i, si := i, si
					children = append(children, vgap(14), layout.Rigid(func(gtx C) D {
						return s.shapeGroup(gtx, th, i, si.s, T(si.title), si.hint, custom)
					}))
				}
				return col(gtx, children...)
			})
		},
		// conflicts
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				children := []layout.FlexChild{
					layout.Rigid(th.Heading(T("When the destination exists")).Layout),
					vgap(8),
				}
				for _, c := range conflictSettingChoices {
					c := c
					children = append(children, layout.Rigid(func(gtx C) D {
						return th.Radio(gtx, &s.conflict, string(c.c), T(c.label), T(c.desc))
					}))
				}
				return col(gtx, children...)
			})
		},
		// other
		func(gtx C) D {
			return Card(gtx, func(gtx C) D {
				return col(gtx,
					layout.Rigid(th.Heading(T("General")).Layout),
					vgap(12),
					layout.Rigid(func(gtx C) D {
						return th.SwitchRow(gtx, &s.del, T("Delete the original archive after extraction"),
							T("Moved to the Recycle Bin; all volumes of a split archive are deleted"))
					}),
					vgap(14),
					layout.Rigid(Divider),
					vgap(14),
					layout.Rigid(func(gtx C) D {
						if s.st.busy() {
							gtx = gtx.Disabled()
						}
						return th.SwitchRow(gtx, &s.menu, T("Explorer context menu"),
							T("For the current user (HKCU), no administrator rights needed"))
					}),
					layout.Rigid(func(gtx C) D {
						if s.menuErr == "" {
							return D{}
						}
						return layout.Inset{Top: 6}.Layout(gtx, th.Text(12, colDanger, s.menuErr).Layout)
					}),
				)
			})
		},
		func(gtx C) D {
			s.st.mu.Lock()
			saveErr := s.st.saveErr
			s.st.mu.Unlock()
			if saveErr != "" {
				return th.Text(12, colDanger, saveErr).Layout(gtx)
			}
			return th.Small(T("Settings file:") + " " + s.st.cfg.Path()).Layout(gtx)
		},
	}
	return th.list(gtx, &s.list, len(sections), func(gtx C, i int) D {
		in := layout.Inset{Left: 28, Right: 28, Bottom: 14}
		if i == 0 {
			in.Top = 28
		}
		return in.Layout(gtx, sections[i])
	})
}

func (s *settings) shapeGroup(gtx C, th *Theme, i int, shape config.Shape, title, hint string, custom bool) D {
	enum := &s.shapes[i]
	if !custom {
		// show the effective action, read-only
		enum = &s.shown[i]
		enum.Value = string(s.st.cfg.Resolve(s.st.cfg.Policy, shape))
		gtx = gtx.Disabled()
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx C) D {
			return row(gtx,
				layout.Rigid(th.Body(title).Layout),
				hgap(8),
				layout.Rigid(th.Small(hint).Layout),
			)
		}),
		vgap(2),
	}
	for _, a := range config.ActionsFor(shape) {
		a := a
		children = append(children, layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 4}.Layout(gtx, func(gtx C) D {
				return th.Radio(gtx, enum, string(a), T(config.ActionLabel(shape, a)), "")
			})
		}))
	}
	return col(gtx, children...)
}
