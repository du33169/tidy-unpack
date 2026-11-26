package ui

import (
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/widget"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/archive"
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
	rule           widget.Enum
	shapes         [4]widget.Enum
	shown          [4]widget.Enum // read-only display of the effective action
	conflict       widget.Enum
	del            widget.Bool
	nested         widget.Bool
	menu           widget.Bool
	menuErr        string
	list           widget.List
	pathSynced     string

	book            widget.Bool // password book
	passwords       widget.Editor
	concurrency     widget.Editor
	concurrencyEdit bool // the concurrency field has the focus
	showInPrompt    widget.Bool
}

var ruleChoices = []struct {
	r           config.Rule
	label, desc string
}{
	{config.RuleDefault, M("Default"), M("Pick the tidiest result for each kind of content")},
	{config.RuleParent, M("Create parent folder"), M("Always put the content into a new folder named after the archive")},
	{config.RuleHere, M("Extract here"), M("Put the content straight into the destination as it is, without a parent folder")},
	{config.RuleAsk, M("Ask every time"), M("Show the content tree every time and choose which levels to keep")},
	{config.RulePerType, M("Set per type"), M("Configure the four content types below")},
}

func ruleDesc(r string) string {
	for _, c := range ruleChoices {
		if string(c.r) == r {
			return T(c.desc)
		}
	}
	return ""
}

// withExample appends "· Example: …" to a description, on the same line.
func withExample(desc, example string) string {
	if example == "" {
		return desc
	}
	return desc + "  ·  " + T("Example: {{.Example}}", "Example", example)
}

// shapeDesc is the description of action a for a content type, with the result for x.zip.
func shapeDesc(shape config.Shape, a config.Action) string {
	d := config.ActionDesc(shape, a)
	if d == "" {
		return ""
	}
	return withExample(T(d), config.ActionResult(shape, a))
}

func conflictDesc(v string) string {
	for _, c := range conflictSettingChoices {
		if string(c.c) == v {
			ex := ""
			if c.example != "" {
				ex = T(c.example)
			}
			return withExample(T(c.desc), ex)
		}
	}
	return ""
}

var shapeInfo = []struct {
	s     config.Shape
	title string
}{
	{config.ShapeSingleFile, M("Content is a single file")},
	{config.ShapeSingleDir, M("Content is a single folder")},
	{config.ShapeNested, M("Content is a chain of nested folders")},
	{config.ShapeMultiple, M("Content is multiple files or folders")},
}

var conflictSettingChoices = []struct {
	c                    config.Conflict
	label, desc, example string
}{
	{config.ConflictAsk, M("Ask every time"), M("Let me choose on each conflict"), ""},
	{config.ConflictRename, M("Rename the new one"), M("Keep the existing item; name the new one \"name (1)\""),
		M("x exists → the new content goes to x (1)")},
	{config.ConflictOverwrite, M("Merge and overwrite"), M("Merge into the existing folder; files with the same name are replaced"),
		M("x/a.txt exists → replaced by the new a.txt; other files in x are kept")},
	{config.ConflictSkip, M("Merge and skip"), M("Merge into the existing folder; existing files are kept"),
		M("x/a.txt exists → the old one is kept; the other new files are added to x")},
	{config.ConflictReplace, M("Delete and replace"), M("Move the existing item to the Recycle Bin, then put the new one"),
		M("x exists → the old x goes to the Recycle Bin and the new x takes its place")},
}

func newSettings(st *state) *settings {
	s := &settings{st: st}
	s.list.Axis = layout.Vertical
	s.path.SingleLine = true
	s.concurrency.SingleLine = true
	s.concurrency.Filter = "0123456789"
	s.concurrency.MaxLen = 2
	s.load()
	return s
}

// load copies config values into widgets.
func (s *settings) load() {
	c := s.st.cfg
	s.lang.Value = c.UI.Language
	if s.lang.Value == "" {
		s.lang.Value = "system"
	}
	s.path.SetText(c.Integration.SevenZipPath)
	s.pathSynced = c.Integration.SevenZipPath
	s.rule.Value = string(c.Rule.Global)
	for i, si := range shapeInfo {
		s.shapes[i].Value = string(*c.ShapeAction(si.s))
	}
	s.conflict.Value = string(c.Behavior.OnConflict)
	s.del.Value = c.Behavior.DeleteArchiveAfterExtract
	s.nested.Value = c.Behavior.ExtractNestedArchives
	s.book.Value = c.PasswordBook.Enabled
	s.passwords.SetText(strings.Join(c.PasswordBook.Passwords, "\n"))
	s.concurrency.SetText(strconv.Itoa(c.PasswordBook.MaxConcurrency))
	s.showInPrompt.Value = c.PasswordBook.ShowInPrompt
}

// splitPasswords returns the non-empty lines of the password list, as typed
// (spaces may be part of a password).
func splitPasswords(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	return slices.DeleteFunc(lines, func(l string) bool { return l == "" })
}

// updateBook handles the password book card and reports whether the settings
// were changed.
func (s *settings) updateBook(gtx C) (changed bool) {
	b := &s.st.cfg.PasswordBook
	// the list may have been changed elsewhere (a password saved when asked)
	if !slices.Equal(splitPasswords(s.passwords.Text()), b.Passwords) {
		s.passwords.SetText(strings.Join(b.Passwords, "\n"))
	}
	if s.book.Update(gtx) {
		b.Enabled = s.book.Value
		changed = true
	}
	gtx = s.bookContext(gtx)
	for {
		ev, ok := s.passwords.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			b.Passwords = splitPasswords(s.passwords.Text())
			changed = true
		}
	}
	for {
		ev, ok := s.concurrency.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			// out of range or empty: keep the last valid value
			n, err := strconv.Atoi(s.concurrency.Text())
			if err == nil && n >= 1 && n <= config.MaxPasswordConcurrency && n != b.MaxConcurrency {
				b.MaxConcurrency = n
				changed = true
			}
		}
	}
	// when the field is left, show the value in effect
	focused := gtx.Focused(&s.concurrency)
	if v := strconv.Itoa(b.MaxConcurrency); s.concurrencyEdit && !focused && s.concurrency.Text() != v {
		s.concurrency.SetText(v)
	}
	s.concurrencyEdit = focused
	if s.showInPrompt.Update(gtx) {
		b.ShowInPrompt = s.showInPrompt.Value
		changed = true
	}
	return changed
}

func (s *settings) setSevenZip(p string) {
	s.st.cfg.Integration.SevenZipPath = p
	s.st.save()
	s.st.refresh()
}

func (s *settings) update(gtx C) {
	c := s.st.cfg
	changed := false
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
	if s.rule.Update(gtx) {
		c.Rule.Global = config.Rule(s.rule.Value)
		changed = true
	}
	for i, si := range shapeInfo {
		if s.shapes[i].Update(gtx) {
			*c.ShapeAction(si.s) = config.Action(s.shapes[i].Value)
			changed = true
		}
	}
	if s.conflict.Update(gtx) {
		c.Behavior.OnConflict = config.Conflict(s.conflict.Value)
		changed = true
	}
	if s.del.Update(gtx) {
		c.Behavior.DeleteArchiveAfterExtract = s.del.Value
		changed = true
	}
	if s.nested.Update(gtx) {
		c.Behavior.ExtractNestedArchives = s.nested.Value
		changed = true
	}
	if s.updateBook(gtx) {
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
	custom := s.rule.Value == string(config.RulePerType)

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
				return th.SegmentedRow(gtx, th.Heading(T("Language")).Layout, &s.lang, segs, "")
			})
		},
		func(gtx C) D { return s.integrationCard(gtx, th) },
		func(gtx C) D { return s.extractionCard(gtx, th, custom) },
		func(gtx C) D { return s.behaviorCard(gtx, th) },
		func(gtx C) D { return s.passwordBookCard(gtx, th) },
		func(gtx C) D {
			s.st.mu.Lock()
			saveErr := s.st.saveErr
			s.st.mu.Unlock()
			if saveErr != "" {
				return th.Text(12, colDanger, saveErr).Layout(gtx)
			}
			return D{}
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

// labeledDivider is a hairline with a small label in the middle.
func labeledDivider(gtx C, th *Theme, label string) D {
	line := func(gtx C) D {
		return layout.Center.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return Divider(gtx)
		})
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, line),
		hgap(10),
		layout.Rigid(th.Text(12, colMuted, label).Layout),
		hgap(10),
		layout.Flexed(1, line),
	)
}

// cardSections is a card with a heading and items separated by dividers.
func cardSections(gtx C, th *Theme, heading string, items ...layout.Widget) D {
	return Card(gtx, func(gtx C) D {
		children := []layout.FlexChild{layout.Rigid(th.Heading(heading).Layout)}
		for i, w := range items {
			if i > 0 {
				children = append(children, vgap(16), layout.Rigid(Divider))
			}
			children = append(children, vgap(16), layout.Rigid(w))
		}
		return col(gtx, children...)
	})
}

// integrationCard: 7-Zip and the Explorer context menu.
func (s *settings) integrationCard(gtx C, th *Theme) D {
	return cardSections(gtx, th, T("Integration"),
		func(gtx C) D {
			ver, szErr, _ := s.st.status()
			return col(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
						layout.Rigid(th.Subheading("7-Zip").Layout),
						hgap(12),
						layout.Flexed(1, func(gtx C) D {
							l := th.Text(12.5, colSuccess, T("Ready · version {{.Version}}", "Version", ver))
							if ver == "" {
								l = th.Text(12.5, colWarn, T("Not usable")+" · "+szErr)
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
						layout.Rigid(func(gtx C) D { return th.Button(gtx, &s.detect, btnSecondary, T("Detect")) }),
					)
				}),
			)
		},
		func(gtx C) D {
			_, _, menu := s.st.status()
			outdated := menu == winx.MenuOutdated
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

// extractionCard: the auto extraction rule and the per-content-type actions.
// The per-type part is introduced by a divider with a centered label, so it
// reads as a section of the card rather than another option.
func (s *settings) extractionCard(gtx C, th *Theme, custom bool) D {
	return Card(gtx, func(gtx C) D {
		segs := make([]segment, len(ruleChoices))
		for i, r := range ruleChoices {
			segs[i] = segment{string(r.r), T(r.label)}
		}
		desc := T("Used when the auto extraction rule is \"Set per type\".")
		if !custom {
			desc = T("Decided by the current rule; the effective choice is shown.")
		}
		children := []layout.FlexChild{
			layout.Rigid(th.Heading(T("Extraction")).Layout),
			vgap(16),
			layout.Rigid(func(gtx C) D {
				return th.SegmentedRow(gtx, th.Subheading(T("Auto extraction rule")).Layout,
					&s.rule, segs, ruleDesc(s.rule.Value))
			}),
			vgap(20),
			layout.Rigid(func(gtx C) D { return labeledDivider(gtx, th, T("Per content type")) }),
			vgap(4),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				l := th.Small(desc)
				l.Alignment = text.Middle
				return l.Layout(gtx)
			}),
		}
		for i, si := range shapeInfo {
			i, si := i, si
			children = append(children, vgap(14), layout.Rigid(func(gtx C) D {
				return s.shapeGroup(gtx, th, i, si.s, T(si.title), "x.zip → "+config.ShapeSample(si.s), custom)
			}))
		}
		return col(gtx, children...)
	})
}

// behaviorCard: destination conflicts and deleting the original archive.
func (s *settings) behaviorCard(gtx C, th *Theme) D {
	return cardSections(gtx, th, T("Behavior"),
		func(gtx C) D {
			segs := make([]segment, len(conflictSettingChoices))
			for i, c := range conflictSettingChoices {
				segs[i] = segment{string(c.c), T(c.label)}
			}
			return th.SegmentedRow(gtx, th.Subheading(T("When the destination exists")).Layout,
				&s.conflict, segs, conflictDesc(s.conflict.Value))
		},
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

// bookContext disables everything but the switch while the book is off.
func (s *settings) bookContext(gtx C) C {
	if !s.book.Value {
		return gtx.Disabled()
	}
	return gtx
}

// passwordBookCard: the passwords tried on encrypted archives before asking.
func (s *settings) passwordBookCard(gtx C, th *Theme) D {
	return cardSections(gtx, th, T("Password book"),
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Subheading(T("Use the password book")).Layout),
						vgap(4),
						layout.Rigid(th.Muted(T("Try the saved passwords on encrypted archives before asking. Archives whose password cannot be checked quickly are skipped.")).Layout),
					)
				}),
				hgap(12),
				layout.Rigid(func(gtx C) D { return th.Switch(gtx, &s.book) }),
			)
		},
		func(gtx C) D {
			return col(gtx,
				layout.Rigid(th.Subheading(T("Passwords")).Layout),
				vgap(4),
				layout.Rigid(th.Muted(T("One per line. Saved as plain text in the settings file.")).Layout),
				vgap(10),
				layout.Rigid(func(gtx C) D {
					gtx = s.bookContext(gtx)
					// a few lines tall, scrolls when the list is longer
					gtx.Constraints.Min.Y = gtx.Dp(104)
					gtx.Constraints.Max.Y = gtx.Dp(208)
					return th.Field(gtx, &s.passwords, "")
				}),
			)
		},
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Subheading(T("Maximum simultaneous attempts")).Layout),
						vgap(4),
						layout.Rigid(th.Muted(T("Each attempt runs its own 7-Zip process (1–{{.Max}}).",
							"Max", config.MaxPasswordConcurrency)).Layout),
					)
				}),
				hgap(12),
				layout.Rigid(func(gtx C) D {
					gtx = s.bookContext(gtx)
					gtx.Constraints.Max.X = gtx.Dp(64)
					return th.Field(gtx, &s.concurrency, "")
				}),
			)
		},
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Subheading(T("Choose from the list when asked for a password")).Layout),
						vgap(4),
						layout.Rigid(th.Muted(T("Adds a drop-down list of the saved passwords to the password dialog.")).Layout),
					)
				}),
				hgap(12),
				layout.Rigid(func(gtx C) D { return th.Switch(s.bookContext(gtx), &s.showInPrompt) }),
			)
		},
	)
}

func (s *settings) shapeGroup(gtx C, th *Theme, i int, shape config.Shape, title, hint string, custom bool) D {
	enum := &s.shapes[i]
	if !custom {
		// show the effective action, read-only
		enum = &s.shown[i]
		enum.Value = string(s.st.cfg.Resolve(s.st.cfg.Rule.Global, shape))
		gtx = gtx.Disabled()
	}
	actions := config.ActionsFor(shape)
	segs := make([]segment, len(actions))
	for i, a := range actions {
		segs[i] = segment{string(a), T(config.ActionLabel(a))}
	}
	desc := shapeDesc(shape, config.Action(enum.Value))
	heading := func(gtx C) D {
		return row(gtx,
			layout.Rigid(th.Body(title).Layout),
			hgap(8),
			layout.Rigid(th.Small(hint).Layout),
		)
	}
	return th.SegmentedRow(gtx, heading, enum, segs, desc)
}
