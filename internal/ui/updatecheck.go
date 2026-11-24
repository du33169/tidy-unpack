package ui

import (
	"context"
	"errors"
	"image/color"

	"gioui.org/io/pointer"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"tidyunpack/internal/update"
	"tidyunpack/internal/winx"
)

// updateChecker is the "Check for updates" button of the About page and the
// status text next to it. UI thread only, except for the request itself.
type updateChecker struct {
	st    *state
	btn   widget.Clickable
	badge widget.Clickable // sidebar "new version" badge

	checking bool
	done     bool          // res or err holds the last result
	res      update.Result // when err == nil
	err      error
}

// start queries GitHub off the UI thread. It does not use state.background:
// a slow network must not disable the other pages. A silent check (the one
// at startup) forgets a failure instead of reporting it.
func (u *updateChecker) start(silent bool) {
	u.checking, u.done = true, false
	go func() {
		res, err := update.Check(context.Background(), Version)
		u.st.post(func() {
			u.checking, u.done, u.res, u.err = false, true, res, err
			if silent && err != nil {
				u.done = false
			}
		})
	}()
}

// newer: the last check found a release newer than the running version.
func (u *updateChecker) newer() bool {
	return u.done && u.err == nil && u.res.Newer
}

// badgeLayout draws the "new version" pill for the sidebar, or nothing; a
// click opens the release page.
func (u *updateChecker) badgeLayout(gtx C, th *Theme) D {
	if u.badge.Clicked(gtx) && u.newer() {
		go winx.OpenURL(u.res.URL)
	}
	if !u.newer() {
		return D{}
	}
	return u.badge.Layout(gtx, func(gtx C) D {
		d := th.Badge(gtx, badgeNew, T("New version {{.Version}}", "Version", u.res.Tag))
		defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		return d
	})
}

// downloadable: a release worth opening was found (newer, or any on a dev
// build).
func (u *updateChecker) downloadable() bool {
	return u.done && u.err == nil && (u.res.Newer || !u.res.Comparable)
}

// update handles the button: open the release page once one was found,
// otherwise (re)check.
func (u *updateChecker) update(gtx C) {
	if !u.btn.Clicked(gtx) || u.checking {
		return
	}
	if u.downloadable() {
		go winx.OpenURL(u.res.URL)
	} else {
		u.start(false)
	}
}

// status is the text left of the button and its color.
func (u *updateChecker) status() (string, color.NRGBA) {
	switch {
	case u.checking:
		return T("Checking…"), colMuted
	case !u.done:
		return "", colMuted
	case errors.Is(u.err, update.ErrNoRelease):
		return T("No release published yet"), colDanger
	case errors.Is(u.err, update.ErrRateLimited):
		return T("Too many requests, try again later"), colDanger
	case u.err != nil:
		return T("Update check failed, check your network"), colDanger
	case !u.res.Comparable:
		return T("Latest release: {{.Version}}", "Version", u.res.Tag), colAccent
	case u.res.Newer:
		return T("New version {{.Version}} available", "Version", u.res.Tag), colAccent
	}
	return T("You are up to date"), colAccent
}

// action is the button: download once a release was found, retry after an
// error.
func (u *updateChecker) action() action {
	switch {
	case u.downloadable():
		return action{&u.btn, T("Go to download")}
	case u.done && u.err != nil:
		return action{&u.btn, T("Retry")}
	}
	return action{&u.btn, T("Check for updates")}
}

// row lays out the "Version" line of the About page.
func (u *updateChecker) row(gtx C, th *Theme, build string) D {
	status, col := u.status()
	return kvStatus(gtx, th, T("Version"), build, "", status, col, u.checking, u.action())
}
