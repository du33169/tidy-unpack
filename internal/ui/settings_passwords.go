package ui

import (
	"slices"
	"strconv"
	"strings"

	"gioui.org/layout"

	"tidyunpack/internal/config"
)

// The "Password book" page: the saved passwords, picked from a list when asked
// for one, or tried automatically before asking.

var bookModeChoices = []struct {
	m           config.PasswordMode
	label, desc string
}{
	{config.PasswordAuto, M("Try automatically"),
		M("Try the saved passwords before asking. Where a password cannot be checked quickly, they are offered in a drop-down list instead.")},
	{config.PasswordManual, M("Choose from a list"),
		M("Password fields get a drop-down list of the saved passwords; nothing is tried by itself.")},
	{config.PasswordOff, M("Off"), M("The saved passwords are kept but not used.")},
}

// splitPasswords returns the non-empty lines of the password list, as typed
// (spaces may be part of a password).
func splitPasswords(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	return slices.DeleteFunc(lines, func(l string) bool { return l == "" })
}

// updateBook handles the password book page and reports whether the settings
// were changed.
func (s *settings) updateBook(gtx C) (changed bool) {
	b := &s.st.cfg.PasswordBook
	// the list may have been changed elsewhere (a password saved when asked)
	if s.passwords.update(gtx, strings.Join(b.Passwords, "\n")) {
		s.applyPasswords()
		changed = true
	}
	cgtx := gtx
	if !b.AutoTry() { // locked like the field
		cgtx = gtx.Disabled()
	}
	if s.concurrency.update(cgtx, strconv.Itoa(b.MaxConcurrency)) && s.applyConcurrency() {
		changed = true
	}
	if s.bookMode.Update(gtx) {
		b.Mode = config.PasswordMode(s.bookMode.Value)
		changed = true
	}
	return changed
}

// applyPasswords sets the committed list of passwords (not saved).
func (s *settings) applyPasswords() {
	b := &s.st.cfg.PasswordBook
	b.Passwords = splitPasswords(s.passwords.ed.Text())
	s.passwords.set(strings.Join(b.Passwords, "\n")) // without the empty lines
}

// applyConcurrency sets the committed number of simultaneous attempts (not
// saved). Out of range or empty, the field shows the value in effect again
// and it reports false.
func (s *settings) applyConcurrency() bool {
	n, err := strconv.Atoi(s.concurrency.ed.Text())
	if err != nil || n < 1 || n > config.MaxPasswordConcurrency {
		s.concurrency.revert()
		return false
	}
	s.st.cfg.PasswordBook.MaxConcurrency = n
	s.concurrency.set(strconv.Itoa(n))
	return true
}

// passwordBookCard: the list, how it is used and how many tries run at once.
func (s *settings) passwordBookCard(gtx C, th *Theme) D {
	// a setting with its title and hint on the left, its control on the right
	setting := func(title, hint string, control layout.Widget) layout.Widget {
		return func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Subheading(title).Layout),
						vgap(4),
						layout.Rigid(th.Muted(hint).Layout),
					)
				}),
				hgap(12),
				layout.Rigid(control),
			)
		}
	}
	return cardSections(gtx, th, "", // the page title says it
		func(gtx C) D {
			return col(gtx,
				layout.Rigid(th.Subheading(T("Passwords")).Layout),
				vgap(4),
				layout.Rigid(th.Muted(T("One per line. Saved as plain text in the settings file.")).Layout),
				vgap(10),
				layout.Rigid(func(gtx C) D {
					// a few lines tall, scrolls when the list is longer
					gtx.Constraints.Min.Y = gtx.Dp(104)
					gtx.Constraints.Max.Y = gtx.Dp(208)
					return th.CommitField(gtx, &s.passwords, "")
				}),
			)
		},
		func(gtx C) D {
			segs := make([]segment, len(bookModeChoices))
			desc := ""
			for i, c := range bookModeChoices {
				segs[i] = segment{string(c.m), T(c.label)}
				if string(c.m) == s.bookMode.Value {
					desc = T(c.desc)
				}
			}
			return th.SegmentedRow(gtx, th.Subheading(T("Use the password book")).Layout, &s.bookMode, segs, desc)
		},
		setting(T("Maximum simultaneous attempts"),
			T("Each attempt runs its own 7-Zip process (1–{{.Max}}).", "Max", config.MaxPasswordConcurrency),
			func(gtx C) D {
				if s.bookMode.Value != string(config.PasswordAuto) { // only automatic tries run several at a time
					gtx = gtx.Disabled()
				}
				gtx.Constraints.Max.X = gtx.Dp(64 + commitButtonsWidth) // room for its buttons
				return th.CommitField(gtx, &s.concurrency, "")
			}),
	)
}
