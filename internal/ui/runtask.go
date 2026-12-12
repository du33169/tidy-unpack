package ui

import (
	"log/slog"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/widget"

	"tidyunpack/internal/config"
)

// ---- task window (command line / context menu) -------------------------

// needsChoice reports whether the rule can lead to "ask" for some content
// shape; then the archives are previewed in the planner first.
func needsChoice(cfg *config.Config, rule config.Rule) bool {
	for _, s := range []config.Shape{config.ShapeSingleFile, config.ShapeSingleDir, config.ShapeNested, config.ShapeMultiple} {
		if cfg.Resolve(rule, s) == config.ActAsk {
			return true
		}
	}
	return false
}

// RunTask extracts the given files in a compact window. When the user has to
// choose the layout it shows the same planner as the home page first, and the
// wizard before anything else if 7-Zip is not configured.
func RunTask(cfg *config.Config, files []string, rule config.Rule) error {
	w := new(app.Window)
	th := NewTheme()
	st := newState(cfg, w)
	st.task = true
	host := &modalHost{inv: w.Invalidate, raise: raiser(w)}
	t := newTasks(st, host)
	var close widget.Clickable
	closing := false
	reported := false // the failures were logged
	started := false
	var plan *planner

	big := needsChoice(cfg, rule)
	slog.Info("task window opening", "files", files, "rule", rule, "preview", big)
	if big {
		w.Option(app.Title(appName), app.Size(880, 640), app.MinSize(640, 480))
	} else {
		w.Option(app.Title(appName), app.Size(600, 460), app.MinSize(480, 360))
	}
	w.Perform(system.ActionCenter)
	// run extracts files under prof: the command's (its rule from the command
	// line), kept by its continuous extraction. With "ask" the preview is
	// shown (again) first.
	run := func(files []string, prof *profile) {
		if !needsChoice(prof.cfg, prof.rule) {
			started = true
			t.Add(files, prof, "")
			return
		}
		if plan != nil { // preview already open: just add the files
			slog.Info("files added to the open preview", "files", files)
			plan.addWith(files, prof)
			return
		}
		slog.Info("showing the preview", "files", files)
		if !big { // the preview needs the larger window
			big = true
			w.Option(app.Size(880, 640), app.MinSize(640, 480))
		}
		// the compact preview has no add button: every archive comes with
		// its task's profile
		plan = newPlanner(st, func() *profile { return newProfile(st.cfg, rule) })
		plan.compact = true
		plan.onExtract = func(items []*planItem, dest string, opt batchOptions) {
			slog.Info("preview confirmed", "items", len(items), "dest", dest)
			plan = nil
			started = true
			t.AddItems(items, dest, opt)
		}
		plan.addWith(files, prof)
	}
	t.onNext = func(path string, prof *profile) { run([]string{path}, prof) }
	// the profile is taken at the start, after the wizard if it is shown
	start := func() { run(files, newProfile(cfg, rule)) }
	defer t.shutdown()
	defer func() {
		if plan != nil {
			plan.close()
		}
	}()
	var wiz *wizard
	// first run: the wizard, then the files. Otherwise the files wait for the
	// check of the saved 7z path; if it is not usable, the task stops with
	// the reason (the path is fixed in the main window's settings).
	checking := false
	var unusable *szStatus
	var openSettings widget.Clickable
	openErr := ""
	if needsWizard(st) {
		slog.Info("first run: showing the setup wizard before extracting")
		// the wizard drew itself in the frame it finished in: draw what follows
		wiz = newWizard(st, func() { wiz = nil; start(); st.invalidate() })
	} else {
		checking = true
	}

	return loop(w, th, cfg, st.drain, nil, func(gtx C) {
		if sz := st.sevenZip(); checking && !sz.checking {
			checking = false
			if sz.version != "" {
				start()
			} else {
				slog.Error("task stopped: 7z is not usable", "path", sz.path, "err", sz.err)
				unusable = &sz
			}
		}
		if wiz != nil {
			wiz.Layout(gtx, th)
			return
		}
		if unusable != nil {
			if close.Clicked(gtx) {
				w.Perform(system.ActionClose)
			}
			if openSettings.Clicked(gtx) {
				if err := st.openMainSettings(); err != nil {
					openErr = err.Error()
				} else {
					w.Perform(system.ActionClose)
				}
			}
			sevenZipErrorPage(gtx, th, *unusable, openErr, &openSettings, &close)
			return
		}
		// the preview is drawn under the dialogs too: jobs queued before it
		// opened (continuous extraction) keep asking for passwords and
		// conflicts meanwhile, and wait for the answer
		host.Layout(gtx, th, func(gtx C) D {
			if plan != nil {
				// disabled while a dialog is shown, like the home page
				plan.update(gtx) // may extract, which closes the preview (plan = nil)
			}
			if plan != nil && plan.empty() {
				// every archive was removed: back to the progress, which
				// is "Nothing to extract" when nothing else was queued
				plan = nil
				started = true
			}
			if plan != nil {
				return choosePage(gtx, th, plan)
			}
			if close.Clicked(gtx) {
				w.Perform(system.ActionClose)
			}
			done, total, failed, finished := t.progress(started)
			// everything succeeded: close right away, no "All done" screen;
			// the window stays open only when something failed
			if finished && failed == 0 && total > 0 && !closing {
				slog.Info("all jobs done, closing the task window", "jobs", total)
				closing = true
				go w.Perform(system.ActionClose)
			}
			if finished && failed > 0 && !reported {
				slog.Warn("jobs finished with failures, the task window stays open", "jobs", total, "failed", failed)
				reported = true
			}
			return layout.UniformInset(22).Layout(gtx, func(gtx C) D {
				title := T("Extracting {{.Current}} of {{.Total}}", "Current", min(done+1, total), "Total", total)
				switch {
				case checking:
					title = T("Checking 7-Zip…")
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

// sevenZipErrorPage: the saved 7z path is not usable, so nothing is
// extracted; the user fixes it in the settings of the main window.
func sevenZipErrorPage(gtx C, th *Theme, sz szStatus, openErr string, openSettings, close *widget.Clickable) D {
	return layout.UniformInset(22).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return pageTitle(gtx, th, T("7-Zip is not usable")) }),
			vgap(16),
			layout.Rigid(th.Text(12.5, colDanger, sz.path+": "+sz.err).Layout),
			vgap(8),
			layout.Rigid(th.Muted(T("Set the path of 7z.exe in the settings, then extract again.")).Layout),
			layout.Rigid(func(gtx C) D {
				if openErr == "" {
					return D{}
				}
				return layout.Inset{Top: 8}.Layout(gtx, th.Text(12, colDanger, openErr).Layout)
			}),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return th.Button(gtx, close, btnSecondary, T("Close")) }),
					hgap(8),
					layout.Rigid(func(gtx C) D { return th.Button(gtx, openSettings, btnPrimary, T("Open settings")) }),
				)
			}),
		)
	})
}

func pageTitle(gtx C, th *Theme, title string) D {
	return row(gtx,
		layout.Rigid(func(gtx C) D { return brandLogo(gtx, 22) }),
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
			layout.Flexed(1, func(gtx C) D { return plan.Layout(gtx, th) }), // never empty: RunTask closes it
		)
	})
}
