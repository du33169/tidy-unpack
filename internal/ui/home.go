package ui

import (
	"image"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

type home struct {
	st      *state
	tasks   *tasks
	planner *planner
	drop    widget.Clickable
	list    widget.List

	clearTasks, detect, gotoSettings, download, addMenu widget.Clickable
	menuErr                                             string
	onSettings                                          func()
}

func newHome(st *state, t *tasks, onSettings func()) *home {
	h := &home{st: st, tasks: t, onSettings: onSettings}
	h.list.Axis = layout.Vertical
	// the settings are read when the first archive is added to the preview,
	// not now: they may change before
	h.planner = newPlanner(st, func() *profile { return newProfile(st.cfg, st.cfg.Rule.Global) })
	h.planner.onExtract = t.AddItems
	// continuous extraction keeps the settings of its task: with "ask" it
	// goes to the preview, otherwise it is queued right away
	t.onNext = func(path string, prof *profile) {
		if needsChoice(prof.cfg, prof.rule) {
			h.planner.addWith([]string{path}, prof)
			return
		}
		t.Add([]string{path}, prof, "")
	}
	return h
}

// AddFiles adds dropped files for preview (UI goroutine).
func (h *home) AddFiles(paths []string) {
	h.planner.Add(paths)
}

func (h *home) update(gtx C) {
	if h.drop.Clicked(gtx) {
		h.planner.pickFiles()
	}
	if h.clearTasks.Clicked(gtx) {
		h.tasks.clearFinished()
	}
	if h.detect.Clicked(gtx) {
		h.st.background(func() {
			d, ok := sevenzip.Detect()
			if !ok {
				return
			}
			h.st.refreshWith(d.Path)
			h.st.post(func() {
				h.st.cfg.Integration.SevenZipPath = d.Path
				h.st.save()
			})
		})
	}
	if h.gotoSettings.Clicked(gtx) {
		h.onSettings()
	}
	if h.download.Clicked(gtx) {
		go winx.OpenURL(downloadURL)
	}
	if h.addMenu.Clicked(gtx) {
		h.menuErr = ""
		h.st.setMenu(true, func(err error) {
			if err != nil {
				h.st.post(func() { h.menuErr = err.Error() })
			}
		})
	}
}

func (h *home) Layout(gtx C, th *Theme) D {
	h.update(gtx)
	h.planner.update(gtx) // before planner.empty() is read below
	pad := layout.Inset{Left: 28, Right: 28}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 28, Right: 28, Top: 26, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return col(gtx,
					layout.Rigid(th.Title(T("Extract")).Layout),
					vgap(4),
					layout.Rigid(th.Muted(T("Add archives, preview the result, then extract.")).Layout),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return pad.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = gtx.Constraints.Max
				if !h.planner.empty() {
					return h.planner.Layout(gtx, th)
				}
				return h.idle(gtx, th)
			})
		}),
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 28, Right: 28, Top: 12, Bottom: 16}.Layout(gtx, func(gtx C) D { return h.statusBar(gtx, th) })
		}),
	)
}

// idle: drop zone, then the task list.
func (h *home) idle(gtx C, th *Theme) D {
	jobs := h.tasks.snapshot()
	ready := h.st.sevenZipOK()
	if len(jobs) == 0 {
		if !ready {
			gtx = gtx.Disabled()
		}
		// a bounded, centred zone with air around it instead of the whole page
		return layout.Inset{Top: 8, Bottom: 24, Left: 24, Right: 24}.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			return layout.Center.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(640))
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return h.dropZone(gtx, th, min(gtx.Constraints.Max.Y, gtx.Dp(300)), ready)
			})
		})
	}
	sections := []layout.Widget{
		func(gtx C) D {
			if !ready {
				gtx = gtx.Disabled()
			}
			return h.dropZone(gtx, th, gtx.Dp(110), ready)
		},
		func(gtx C) D {
			return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
				return row(gtx,
					layout.Flexed(1, th.Heading(T("Tasks")).Layout),
					layout.Rigid(func(gtx C) D { return th.Button(gtx, &h.clearTasks, btnGhost, T("Clear finished")) }),
				)
			})
		},
	}
	for _, j := range jobs {
		j := j
		sections = append(sections, func(gtx C) D { return h.tasks.row(gtx, th, j) })
	}
	return th.list(gtx, &h.list, len(sections), func(gtx C, i int) D {
		return layout.Inset{Bottom: 10}.Layout(gtx, sections[i])
	})
}

// dropZone draws the zone; ready is whether 7-Zip is usable. A disabled gtx
// alone may just mean a dialog is shown above the page.
func (h *home) dropZone(gtx C, th *Theme, height int, ready bool) D {
	enabled := gtx.Enabled()
	return h.drop.Layout(gtx, func(gtx C) D {
		sz := image.Pt(gtx.Constraints.Max.X, height)
		hover := enabled && (h.drop.Hovered() || h.st.dragging())
		bg, border := colSubtle, colBorderHi
		if hover {
			bg, border = colAccentSoft, colAccent
		}
		r := gtx.Dp(12)
		fillRRect(gtx, sz, r, bg)
		strokeRRect(gtx, sz, r, float32(gtx.Dp(1.5)), border)
		if enabled {
			st := clip.Rect{Max: sz}.Push(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			st.Pop()
		}
		g := gtx
		g.Constraints = layout.Exact(sz)
		layout.Center.Layout(g, func(gtx C) D {
			if !ready {
				return th.Muted(T("Set up 7-Zip first")).Layout(gtx)
			}
			title, sub := T("Drop archives here"), T("or click to browse · multiple files and split volumes supported")
			if h.st.dragging() {
				title, sub = T("Release to add"), N("{{.Count}} item", "{{.Count}} items", h.st.dragCount())
			}
			return row(gtx,
				layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 30) }),
				hgap(14),
				layout.Rigid(func(gtx C) D {
					return col(gtx,
						layout.Rigid(th.Heading(title).Layout),
						vgap(2),
						layout.Rigid(th.Muted(sub).Layout),
					)
				}),
			)
		})
		return D{Size: sz}
	})
}

// statusBar is one slim line while everything is fine; actions appear only
// when 7-Zip or the context menu needs attention.
func (h *home) statusBar(gtx C, th *Theme) D {
	ver, _, menu := h.st.status()
	path := h.st.cfg.Integration.SevenZipPath
	if h.st.busy() {
		gtx = gtx.Disabled()
	}
	item := func(ok bool, label string, actions ...layout.FlexChild) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			c := colWarn
			if ok {
				c = colSuccess
			}
			children := []layout.FlexChild{
				layout.Rigid(func(gtx C) D { return dot(gtx, c, 7) }),
				hgap(7),
				layout.Rigid(th.Text(12.5, colMuted, label).Layout),
			}
			for _, a := range actions {
				children = append(children, hgap(4), a)
			}
			return row(gtx, children...)
		})
	}
	var sz layout.FlexChild
	if ver != "" {
		sz = item(true, "7-Zip "+ver)
	} else {
		msg := T("7-Zip not found")
		if path != "" {
			msg = T("7-Zip is not usable")
		}
		sz = item(false, msg,
			layout.Rigid(func(gtx C) D { return th.Button(gtx, &h.detect, btnGhost, T("Detect")) }),
			layout.Rigid(func(gtx C) D { return th.Button(gtx, &h.gotoSettings, btnGhost, T("Set path")) }),
			layout.Rigid(func(gtx C) D { return th.Button(gtx, &h.download, btnGhost, T("Download")) }),
		)
	}
	var cm layout.FlexChild
	switch menu {
	case winx.MenuInstalled:
		cm = item(true, T("Context menu enabled"))
	case winx.MenuOutdated:
		cm = item(false, T("Context menu points to an old location"),
			layout.Rigid(func(gtx C) D { return th.Button(gtx, &h.addMenu, btnGhost, T("Update context menu")) }))
	default:
		cm = item(false, T("Context menu not enabled"),
			layout.Rigid(func(gtx C) D { return th.Button(gtx, &h.addMenu, btnGhost, T("Add context menu")) }))
	}
	return col(gtx,
		layout.Rigid(Divider),
		vgap(10),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, sz, hgap(24), cm)
		}),
		layout.Rigid(func(gtx C) D {
			if h.menuErr == "" {
				return D{}
			}
			return layout.Inset{Top: 6}.Layout(gtx, th.Text(12, colDanger, h.menuErr).Layout)
		}),
	)
}
