package ui

import (
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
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
	pressTag  bool // the target of the presses on the page (see Layout)

	// general
	lang           dropdown
	theme          widget.Enum
	path           commitField
	browse, detect widget.Clickable
	detecting      bool
	detectErr      string // why "Detect" found no usable 7z
	menu           widget.Bool
	menuErr        string
	logging        widget.Bool
	openLogs       widget.Clickable
	logErr         string // why the log file or folder could not be made

	// extraction
	rule   widget.Enum
	shapes [4]dropdown
	shown  [4]dropdown // read-only display of the effective action
	del    widget.Bool
	nested widget.Bool

	// password book
	passwords   commitField
	bookMode    widget.Enum
	concurrency commitField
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
		return T("Passwords saved in advance for encrypted archives.")
	}
	// Language selection is temporarily disabled.
	// return T("Language, theme, 7-Zip integration and what happens around an extraction.")
	return T("Theme, 7-Zip integration and what happens around an extraction.")
}

func newSettings(st *state) *settings {
	s := &settings{st: st}
	s.list.Axis = layout.Vertical
	s.path = newCommitField(true)
	s.passwords = newCommitField(false) // Enter starts a new line
	s.concurrency = newCommitField(true)
	s.concurrency.ed.Filter = "0123456789"
	s.concurrency.ed.MaxLen = 2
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
	s.path.set(c.Integration.SevenZipPath)
	s.rule.Value = string(c.Rule.Global)
	for i, si := range shapeInfo {
		s.shapes[i].Value = string(*c.ShapeAction(si.s))
	}
	s.del.Value = c.Behavior.DeleteArchiveAfterExtract
	s.nested.Value = c.Behavior.ExtractNestedArchives
	s.logging.Value = c.Log.Enabled
	s.passwords.set(strings.Join(c.PasswordBook.Passwords, "\n"))
	s.bookMode.Value = string(c.PasswordBook.Mode)
	s.concurrency.set(strconv.Itoa(c.PasswordBook.MaxConcurrency))
}

// fields are the text fields of all the pages.
func (s *settings) fields() []*commitField {
	return []*commitField{&s.path, &s.passwords, &s.concurrency}
}

// commit applies the text fields not committed yet: the page is left or
// the window closes.
func (s *settings) commit() {
	if s.path.dirty() {
		s.setSevenZip(s.path.ed.Text()) // saves
	}
	changed := false
	if s.passwords.dirty() {
		s.applyPasswords()
		changed = true
	}
	if s.concurrency.dirty() && s.applyConcurrency() {
		changed = true
	}
	if changed {
		s.st.save()
	}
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
	// a press on the page outside the text fields leaves the field being
	// edited, which commits it (see commitField)
	pressed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.pressTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Press {
			pressed = true
		}
	}
	s.update(gtx) // the fields see whether the press was theirs
	if pressed && !slices.ContainsFunc(s.fields(), func(f *commitField) bool { return f.pressed }) {
		gtx.Execute(key.FocusCmd{})
	}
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
	dims := col(gtx,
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
	// over the page, without taking the presses from what is under it
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &s.pressTag)
	return dims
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
