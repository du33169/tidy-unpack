package ui

import (
	"time"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"tidyunpack/internal/config"
)

// ---- task window (command line / context menu) -------------------------

// needsChoice reports whether the policy can lead to "ask" for some content
// shape; then the archives are previewed in the planner first.
func needsChoice(cfg *config.Config, policy config.Policy) bool {
	for _, s := range []config.Shape{config.ShapeSingleFile, config.ShapeSingleDir, config.ShapeNested, config.ShapeMultiple} {
		if cfg.Resolve(policy, s) == config.ActAsk {
			return true
		}
	}
	return false
}

// RunTask extracts the given files in a compact window. When the user has to
// choose the layout it shows the same planner as the home page first, and the
// wizard before anything else if 7-Zip is not configured.
func RunTask(cfg *config.Config, files []string, policy config.Policy) error {
	w := new(app.Window)
	th := NewTheme()
	st := newState(cfg, w)
	host := &modalHost{inv: w.Invalidate, raise: raiser(w)}
	t := newTasks(st, host)
	var close widget.Clickable
	var closeAt time.Time
	started := false
	var plan *planner

	choose := needsChoice(cfg, policy)
	if choose {
		w.Option(app.Title(appName), app.Size(880, 640), app.MinSize(640, 480))
	} else {
		w.Option(app.Title(appName), app.Size(600, 460), app.MinSize(480, 360))
	}
	w.Perform(system.ActionCenter)
	start := func() {
		if !choose {
			started = true
			t.Add(files, policy, "")
			return
		}
		plan = newPlanner(st, policy)
		plan.compact = true
		plan.onExtract = func(items []*planItem, dest string, del bool) {
			sets, plans := jobsFor(items, del)
			plan = nil
			started = true
			t.AddPlanned(sets, plans, policy, dest)
		}
		plan.Add(files)
	}
	defer t.shutdown()
	defer func() {
		if plan != nil {
			plan.close()
		}
	}()
	var wiz *wizard
	if needsWizard(st) {
		wiz = newWizard(st, func() { wiz = nil; start() })
	} else {
		start()
	}

	return loop(w, st.drain, nil, func(gtx C) {
		if wiz != nil {
			wiz.Layout(gtx, th)
			return
		}
		if plan != nil {
			choosePage(gtx, th, plan)
			return
		}
		if close.Clicked(gtx) {
			w.Perform(system.ActionClose)
		}
		done, total, failed, busy := t.summary()
		finished := started && !busy && done == total
		// auto close shortly after everything succeeded
		if finished && failed == 0 && total > 0 {
			if closeAt.IsZero() {
				closeAt = gtx.Now.Add(1200 * time.Millisecond)
			}
			if gtx.Now.After(closeAt) {
				w.Perform(system.ActionClose)
			} else {
				gtx.Execute(op.InvalidateCmd{At: closeAt})
			}
		}
		host.Layout(gtx, th, func(gtx C) D {
			return layout.UniformInset(22).Layout(gtx, func(gtx C) D {
				title := T("Extracting {{.Current}} of {{.Total}}", "Current", min(done+1, total), "Total", total)
				switch {
				case total == 0 && started:
					title = T("Nothing to extract")
				case finished && failed > 0:
					title = N("Finished, {{.Count}} failed", "Finished, {{.Count}} failed", failed)
				case finished:
					title = T("All done")
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return pageTitle(gtx, th, title) }),
					vgap(16),
					layout.Flexed(1, func(gtx C) D { return t.Layout(gtx, th) }),
					vgap(12),
					layout.Rigid(func(gtx C) D {
						return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								if !finished && total > 0 {
									return D{}
								}
								return th.Button(gtx, &close, btnSecondary, T("Close"))
							}),
						)
					}),
				)
			})
		})
	})
}

func pageTitle(gtx C, th *Theme, title string) D {
	return row(gtx,
		layout.Rigid(func(gtx C) D { return icon(gtx, icUnarch, colAccent, 22) }),
		hgap(10),
		layout.Rigid(th.Title(title).Layout),
	)
}

// choosePage is the planner as a whole window: no card around it.
func choosePage(gtx C, th *Theme, plan *planner) D {
	return layout.Inset{Top: 22, Bottom: 20, Left: 22, Right: 22}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return pageTitle(gtx, th, T("Choose how to extract")) }),
			vgap(14),
			layout.Flexed(1, func(gtx C) D {
				if plan.empty() {
					return layout.Center.Layout(gtx, th.Muted(T("Nothing to extract")).Layout)
				}
				return plan.Layout(gtx, th)
			}),
		)
	})
}
