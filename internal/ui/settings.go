package ui

import (
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
)

// The settings pages of the navigation rail: rules, password book and
// general. Each page has its own file (settings_*.go) with its
// cards and the handling of their input. They share one settings value, as
// they share the settings file: only the display is split.

type settings struct {
	st *state

	pageShown settingsPage // the page the list's scroll position belongs to
	list      widget.List

	// general
	lang           widget.Enum
	theme          widget.Enum
	path           widget.Editor
	pathSynced     string
	browse, detect widget.Clickable
	detecting      bool
	detectErr      string // why "Detect" found no usable 7z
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

type settingsPage int

const (
	pageExtraction settingsPage = iota
	pagePasswords
	pageGeneral
)

// title is the page's name, in the navigation rail and above its cards.
func (p settingsPage) title() string {
	switch p {
	case pageExtraction:
		return T("Rules")
	case pagePasswords:
		return T("Password book")
	}
	return T("General")
}

// subtitle says what the page is for, under its title.
func (p settingsPage) subtitle() string {
	switch p {
	case pageExtraction:
		return T("How the content of an archive is placed in the destination.")
	case pagePasswords:
		return T("Passwords tried or offered when an archive is encrypted.")
	}
	return T("Language, theme, 7-Zip integration and what happens around an extraction.")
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
	s.theme.Value = string(c.UI.Theme)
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

// update handles the input of every page (the hidden ones have none, but keep
// their widgets in sync with the config) and saves what was changed.
func (s *settings) update(gtx C) {
	changed := s.updateGeneral(gtx)
	if s.updateExtraction(gtx) {
		changed = true
	}
	if s.updateBook(gtx) {
		changed = true
	}
	if changed {
		s.st.save()
	}
}

// cards returns the cards of a page.
func (s *settings) cards(th *Theme, page settingsPage) []layout.Widget {
	switch page {
	case pageExtraction:
		return []layout.Widget{
			func(gtx C) D { return s.extractionCard(gtx, th) },
		}
	case pagePasswords:
		return []layout.Widget{
			func(gtx C) D { return s.passwordBookCard(gtx, th) },
		}
	default:
		return []layout.Widget{
			func(gtx C) D { return s.interfaceCard(gtx, th) },
			func(gtx C) D { return s.integrationCard(gtx, th) },
			func(gtx C) D { return s.behaviorCard(gtx, th) },
		}
	}
}

// Layout draws one of the settings pages.
func (s *settings) Layout(gtx C, th *Theme, page settingsPage) D {
	s.update(gtx)
	if page != s.pageShown { // each page starts at its top
		s.list.Position = layout.Position{}
		s.pageShown = page
	}
	sections := append(s.cards(th, page), func(gtx C) D {
		s.st.mu.Lock()
		saveErr := s.st.saveErr
		s.st.mu.Unlock()
		if saveErr != "" {
			return th.Text(12, colDanger, saveErr).Layout(gtx)
		}
		return D{}
	})

	// the title stays in place; the cards scroll
	return col(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 28, Left: 28, Right: 28, Bottom: 18}.Layout(gtx, func(gtx C) D {
				return col(gtx,
					layout.Rigid(th.Title(page.title()).Layout),
					vgap(4),
					layout.Rigid(th.Muted(page.subtitle()).Layout),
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

// cardSections is a card with a heading (none if "", when the page title says
// it) and items separated by dividers.
func cardSections(gtx C, th *Theme, heading string, items ...layout.Widget) D {
	return Card(gtx, func(gtx C) D {
		var children []layout.FlexChild
		if heading != "" {
			children = append(children, layout.Rigid(th.Heading(heading).Layout), vgap(16))
		}
		for i, w := range items {
			if i > 0 {
				children = append(children, vgap(16), layout.Rigid(Divider), vgap(16))
			}
			children = append(children, layout.Rigid(w))
		}
		return col(gtx, children...)
	})
}
