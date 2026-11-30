package ui

import (
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
)

// The settings page: a fixed title with tabs, and the cards of the shown tab.
// Each tab has its own file (settings_*.go) with its cards and the handling of
// their input. Only the display is split into tabs: the settings file is not.

type settings struct {
	st *state

	page      widget.Enum // settingsPages key of the shown tab
	pageShown string      // the tab the list's scroll position belongs to
	list      widget.List

	// general
	lang           widget.Enum
	path           widget.Editor
	pathSynced     string
	browse, detect widget.Clickable
	menu           widget.Bool
	menuErr        string

	// extraction
	rule   widget.Enum
	shapes [4]widget.Enum
	shown  [4]widget.Enum // read-only display of the effective action
	del    widget.Bool
	nested widget.Bool

	// password book
	passwords       widget.Editor
	bookMode        widget.Enum
	concurrency     widget.Editor
	concurrencyEdit bool // the concurrency field has the focus
}

const (
	pageGeneral    = "general"
	pageExtraction = "extraction"
	pagePasswords  = "passwords"
)

var settingsPages = []struct{ key, label string }{
	{pageGeneral, M("General")},
	{pageExtraction, M("Extraction")},
	{pagePasswords, M("Password book")},
}

func newSettings(st *state) *settings {
	s := &settings{st: st}
	s.page.Value = pageGeneral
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
	s.del.Value = c.Behavior.DeleteArchiveAfterExtract
	s.nested.Value = c.Behavior.ExtractNestedArchives
	s.passwords.SetText(strings.Join(c.PasswordBook.Passwords, "\n"))
	s.bookMode.Value = string(c.PasswordBook.Mode)
	s.concurrency.SetText(strconv.Itoa(c.PasswordBook.MaxConcurrency))
}

// update handles the input of every tab (the hidden ones have none, but keep
// their widgets in sync with the config) and saves what was changed.
func (s *settings) update(gtx C) {
	s.updateGeneral(gtx)
	changed := s.updateExtraction(gtx)
	if s.updateBook(gtx) {
		changed = true
	}
	if changed {
		s.st.save()
	}
	s.page.Update(gtx)
	if s.page.Value != s.pageShown { // each tab starts at its top
		s.list.Position = layout.Position{}
		s.pageShown = s.page.Value
	}
}

// cards returns the cards of the shown tab.
func (s *settings) cards(th *Theme) []layout.Widget {
	switch s.page.Value {
	case pageExtraction:
		return []layout.Widget{
			func(gtx C) D { return s.extractionCard(gtx, th) },
			func(gtx C) D { return s.behaviorCard(gtx, th) },
		}
	case pagePasswords:
		return []layout.Widget{
			func(gtx C) D { return s.passwordBookCard(gtx, th) },
		}
	default:
		return []layout.Widget{
			func(gtx C) D { return s.languageCard(gtx, th) },
			func(gtx C) D { return s.integrationCard(gtx, th) },
		}
	}
}

func (s *settings) Layout(gtx C, th *Theme) D {
	s.update(gtx)
	sections := append(s.cards(th), func(gtx C) D {
		s.st.mu.Lock()
		saveErr := s.st.saveErr
		s.st.mu.Unlock()
		if saveErr != "" {
			return th.Text(12, colDanger, saveErr).Layout(gtx)
		}
		return D{}
	})

	// the title and the tabs stay in place; the tab's cards scroll
	return col(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 28, Left: 28, Right: 28, Bottom: 18}.Layout(gtx, func(gtx C) D {
				segs := make([]segment, len(settingsPages))
				for i, p := range settingsPages {
					segs[i] = segment{p.key, T(p.label)}
				}
				return col(gtx,
					layout.Rigid(th.Title(T("Settings")).Layout),
					vgap(4),
					layout.Rigid(th.Muted(T("Changes are saved automatically.")).Layout),
					vgap(16),
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Min.X = 0 // natural width, left-aligned
						return th.Segmented(gtx, &s.page, segs)
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return th.list(gtx, &s.list, len(sections), func(gtx C, i int) D {
				return layout.Inset{Left: 28, Right: 28, Bottom: 14}.Layout(gtx, sections[i])
			})
		}),
	)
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
