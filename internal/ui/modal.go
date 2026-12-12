package ui

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
	"tidyunpack/internal/sevenzip"
)

// modal is a dialog drawn above the window content.
type modal interface {
	layout(gtx C, th *Theme) D
	finished() bool
	cancel() // answer "cancel" without user input (window closing)
}

// modalHost queues dialogs requested by worker goroutines and implements
// engine.Prompter by blocking until the user answers.
type modalHost struct {
	mu     sync.Mutex
	queue  []modal
	inv    func()
	raise  func() // bring the window to the front when a dialog appears (may be nil)
	closed bool

	// UI thread only
	shown   bool     // a dialog was visible in the previous frame
	scrim   bool     // tag of the scrim's input area (no events are read)
	onClose []func() // run in the first frame after the last dialog is gone
}

// afterClose registers fn to run (on the UI thread, before the page is laid
// out) whenever the last dialog has closed. Pages use it to clear widget
// state that went stale while input was blocked.
func (h *modalHost) afterClose(fn func()) { h.onClose = append(h.onClose, fn) }

func (h *modalHost) push(m modal) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		m.cancel()
		return
	}
	h.queue = append(h.queue, m)
	h.mu.Unlock()
	h.inv()
	if h.raise != nil {
		h.raise()
	}
}

// raiser brings w to the front (and restores it when minimised) without
// blocking the caller: Perform waits for the window thread.
func raiser(w *app.Window) func() {
	return func() { go w.Perform(system.ActionRaise) }
}

// closeAll cancels queued dialogs and any future ones.
func (h *modalHost) closeAll() {
	h.mu.Lock()
	h.closed = true
	q := h.queue
	h.queue = nil
	h.mu.Unlock()
	for _, m := range q {
		m.cancel()
	}
}

func (h *modalHost) top() modal {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.queue) > 0 && h.queue[0].finished() {
		h.queue = h.queue[1:]
	}
	if len(h.queue) == 0 {
		return nil
	}
	return h.queue[0]
}

// Layout draws content and, if any, the active dialog on top. The content
// is disabled while a dialog is shown, which also stops its widgets from
// seeing pointer-leave events; see afterClose.
func (h *modalHost) Layout(gtx C, th *Theme, content layout.Widget) D {
	m := h.top()
	if m == nil {
		if h.shown {
			h.shown = false
			for _, fn := range h.onClose {
				fn()
			}
		}
		return content(gtx)
	}
	h.shown = true
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx C) D { return content(gtx.Disabled()) }),
		layout.Expanded(func(gtx C) D {
			defer clip.Rect{Max: gtx.Constraints.Min}.Push(gtx.Ops).Pop()
			paint.Fill(gtx.Ops, colScrim)
			// an input area, so the page below does not show its cursors
			// (the "not allowed" one of its disabled controls)
			event.Op(gtx.Ops, &h.scrim)
			return D{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(func(gtx C) D {
			return layout.UniformInset(20).Layout(gtx, func(gtx C) D {
				d := m.layout(gtx, th)
				if m.finished() {
					h.inv()
				}
				return d
			})
		}),
	)
}

// answer delivers a dialog result exactly once (user click or window close).
type answer[T any] struct {
	once sync.Once
	done atomic.Bool
	ch   chan T
}

func (a *answer[T]) init()          { a.ch = make(chan T, 1) }
func (a *answer[T]) send(v T)       { a.once.Do(func() { a.done.Store(true); a.ch <- v }) }
func (a *answer[T]) finished() bool { return a.done.Load() }
func (a *answer[T]) wait() T        { return <-a.ch }

// dialogFrame draws the dialog card with a title and a button row.
func dialogFrame(gtx C, th *Theme, width unit.Dp, title, subtitle string, body layout.Widget, buttons ...layout.FlexChild) D {
	frame := func(gtx C, w layout.Widget) D {
		dw := min(gtx.Dp(width), gtx.Constraints.Max.X)
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = dw, dw
		return surface(gtx, colSurface, colBorder, 12, layout.UniformInset(22), w)
	}
	return frame(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				l := th.Text(16, colText, title)
				l.Font.Weight = font.SemiBold
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if subtitle == "" {
					return D{}
				}
				return layout.Inset{Top: 4}.Layout(gtx, th.Muted(subtitle).Layout)
			}),
			vgap(16),
			// the body keeps its natural height; the buttons follow directly
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.Y = 0
				return body(gtx)
			}),
			layout.Rigid(func(gtx C) D {
				if len(buttons) == 0 { // the body has its own button row
					return D{}
				}
				return layout.Inset{Top: 18}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Spacing: layout.SpaceStart, Alignment: layout.Middle}.Layout(gtx, buttons...)
				})
			}),
		)
	})
}

// ---- password -----------------------------------------------------------

type passwordModal struct {
	name    string
	retry   string // why the last password failed; "" = nothing to say
	in      passwordInput
	ok, no  widget.Clickable
	focused bool
	canSave bool // the "save" checkbox is shown
	answer[passwordReply]
}

type passwordReply struct {
	pw   string
	save bool
	ok   bool
}

func newPasswordModal(req engine.PasswordRequest) *passwordModal {
	m := &passwordModal{name: req.ArchiveName, canSave: req.CanSave}
	switch {
	case req.MaybeDamaged:
		m.retry = wrongPasswordText(sevenzip.ErrPasswordOrData)
	case req.Retry:
		m.retry = wrongPasswordText(sevenzip.ErrPassword)
	}
	m.in.init()
	m.in.setChoices(req.Choices)
	m.in.tried = req.BookTried
	m.in.save.Value = req.Save && req.CanSave
	m.answer.init()
	return m
}

func (h *modalHost) Password(req engine.PasswordRequest) (string, bool, bool) {
	m := newPasswordModal(req)
	h.push(m)
	r := m.wait()
	return r.pw, r.save, r.ok
}

func (m *passwordModal) cancel() { m.send(passwordReply{}) }
func (m *passwordModal) finish(ok bool) {
	m.send(passwordReply{m.in.text(), m.in.save.Value, ok})
}

func (m *passwordModal) layout(gtx C, th *Theme) D {
	if !m.focused {
		m.in.focus(gtx)
		m.focused = true
	}
	// a picked password is filled in; Enter or OK confirms
	if submit, _ := m.in.update(gtx); submit {
		m.finish(true)
	}
	if m.ok.Clicked(gtx) {
		m.finish(true)
	}
	if m.no.Clicked(gtx) {
		m.finish(false)
	}
	// a single-line field; the retry hint shares the row with the buttons
	return dialogFrame(gtx, th, 420, T("Password required · {{.Name}}", "Name", m.name),
		T("This archive is encrypted. Enter the password."),
		func(gtx C) D {
			return col(gtx,
				layout.Rigid(func(gtx C) D { return m.in.layoutField(gtx, th, T("Password")) }),
				layout.Rigid(func(gtx C) D {
					// leave room for the checkbox and the button row below
					maxH := max(gtx.Dp(34), min(gtx.Dp(144), gtx.Constraints.Max.Y-gtx.Dp(84)))
					return m.in.layoutList(gtx, th, maxH)
				}),
				layout.Rigid(func(gtx C) D {
					if !m.canSave {
						return D{}
					}
					return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D {
						return m.in.layoutSave(gtx, th, T("Save the password to the password book after a successful extraction"))
					})
				}),
				vgap(16),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D {
							// always claim the full width so the buttons sit at the right
							full := D{Size: image.Pt(gtx.Constraints.Max.X, 0)}
							if m.retry == "" {
								return full
							}
							d := row(gtx,
								layout.Rigid(func(gtx C) D { return icon(gtx, icErr, colDanger, 16) }),
								hgap(6),
								layout.Flexed(1, th.Text(13, colDanger, m.retry).Layout),
							)
							d.Size.X = full.Size.X
							return d
						}),
						hgap(12),
						layout.Rigid(func(gtx C) D { return th.Button(gtx, &m.no, btnSecondary, T("Cancel")) }),
						hgap(8),
						layout.Rigid(func(gtx C) D { return th.Button(gtx, &m.ok, btnPrimary, T("OK")) }),
					)
				}),
			)
		})
}

// ---- conflict -----------------------------------------------------------

type conflictModal struct {
	target string
	rename string // where "rename" puts the new item
	source string // the archive being extracted, at target or inside it
	choice widget.Enum
	all    widget.Bool
	ok, no widget.Clickable
	answer[conflictReply]
}

type conflictReply struct {
	c   config.Conflict
	all bool
	ok  bool
}

var conflictChoices = []struct {
	c           config.Conflict
	label, desc string
}{
	{config.ConflictRename, M("Rename the new one"), M("Keep the existing item; name the new one \"{{.Name}}\"")},
	{config.ConflictOverwrite, M("Merge and overwrite"), M("Merge into the existing folder; files with the same name are replaced")},
	{config.ConflictSkip, M("Merge and skip"), M("Merge into the existing folder; existing files are kept")},
	{config.ConflictReplace, M("Delete and replace"), M("Move the existing item to the Recycle Bin, then put the new one")},
}

// sourceChoices are offered when the existing item is (or holds) the archive
// being extracted (engine.ConflictRequest.Source).
var sourceChoices = []struct {
	c           config.Conflict
	label, desc string
}{
	{config.ConflictRename, M("Rename the new one"), M("Keep the archive; name the new one \"{{.Name}}\"")},
	{config.ConflictReplace, M("Replace the archive"), M("Move the existing item, with the archive, to the Recycle Bin, then put the new one")},
	{config.ConflictSkip, M("Skip the new one"), M("Keep the existing item; the archive is not deleted afterwards")},
}

func (h *modalHost) Conflict(req engine.ConflictRequest) (config.Conflict, bool, bool) {
	m := &conflictModal{target: req.Target, rename: req.RenameTo, source: req.Source}
	m.answer.init()
	m.choice.Value = string(config.ConflictRename)
	h.push(m)
	r := m.wait()
	return r.c, r.all && req.Source == "", r.ok
}

func (m *conflictModal) cancel() { m.send(conflictReply{}) }

func (m *conflictModal) layout(gtx C, th *Theme) D {
	if m.ok.Clicked(gtx) {
		m.send(conflictReply{config.Conflict(m.choice.Value), m.all.Value, true})
	}
	if m.no.Clicked(gtx) {
		m.cancel()
	}
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(420))
	return dialogFrame(gtx, th, 480, T("Destination already exists"), filepath.Base(m.target)+"  ·  "+filepath.Dir(m.target),
		func(gtx C) D {
			children := []layout.FlexChild{}
			choices := conflictChoices
			if m.source != "" {
				choices = sourceChoices
				msg := T("This is the archive being extracted.")
				if !strings.EqualFold(filepath.Clean(m.source), filepath.Clean(m.target)) {
					msg = T("This folder holds the archive being extracted: {{.Name}}", "Name", filepath.Base(m.source))
				}
				children = append(children, layout.Rigid(func(gtx C) D {
					return row(gtx,
						layout.Rigid(func(gtx C) D { return icon(gtx, icErr, colWarn, 16) }),
						hgap(6),
						layout.Flexed(1, th.Text(13, colWarn, msg).Layout),
					)
				}), vgap(8))
			}
			for _, c := range choices {
				c := c
				children = append(children, layout.Rigid(func(gtx C) D {
					return th.Radio(gtx, &m.choice, string(c.c), T(c.label), T(c.desc, "Name", filepath.Base(m.rename)))
				}))
			}
			if m.source == "" {
				children = append(children, vgap(10), layout.Rigid(func(gtx C) D {
					return th.Checkbox(gtx, &m.all, T("Do the same for the remaining conflicts"))
				}))
			}
			return col(gtx, children...)
		},
		layout.Rigid(func(gtx C) D { return th.Button(gtx, &m.no, btnSecondary, T("Cancel extraction")) }),
		hgap(8),
		layout.Rigid(func(gtx C) D { return th.Button(gtx, &m.ok, btnPrimary, T("OK")) }),
	)
}

// ChooseLayout is only reached when no preview plan exists for an archive
// (the UI previews whenever "ask" can happen); fall back to the suggestion.
func (h *modalHost) ChooseLayout(req engine.LayoutRequest) (engine.Keep, bool, bool) {
	return req.Initial, req.DeleteOriginal, true
}

func humanSize(n int64) string {
	const k = 1024
	switch {
	case n < k:
		return fmt.Sprintf("%d B", n)
	case n < k*k:
		return fmt.Sprintf("%.1f KB", float64(n)/k)
	case n < k*k*k:
		return fmt.Sprintf("%.1f MB", float64(n)/k/k)
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/k/k/k)
	}
}
