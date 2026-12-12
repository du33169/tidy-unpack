package ui

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"gioui.org/layout"
	"gioui.org/widget"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
	"tidyunpack/internal/winx"
)

type jobStatus int

const (
	jobPending jobStatus = iota
	jobRunning
	jobDone
	jobCanceled
	jobFailed
)

// profile is what one extraction task runs with: a snapshot of the settings
// and the auto extraction rule, taken when the task starts (the command, or
// the first archive added to an empty preview), and the task's batch options.
// Continuous extraction keeps the profile of the task it comes from, so
// changing the settings meanwhile only affects tasks started later. A profile
// is used on the UI goroutine only; runners get their own clone of cfg.
type profile struct {
	cfg       *config.Config
	rule      config.Rule
	del, cont bool // delete the archive / continuous extraction
}

func newProfile(cfg *config.Config, rule config.Rule) *profile {
	c := cfg.Clone()
	return &profile{cfg: c, rule: rule,
		del: c.Behavior.DeleteArchiveAfterExtract, cont: c.Behavior.ExtractNestedArchives}
}

// next is the profile of the continuous extraction after a job run with plan:
// the same settings (shared, so passwords saved on the way are kept) and the
// batch options the job ran with.
func (p *profile) next(plan engine.Plan) *profile {
	n := *p
	if plan.DeleteOriginal != nil {
		n.del = *plan.DeleteOriginal
	}
	if plan.Continue != nil {
		n.cont = *plan.Continue
	}
	return &n
}

// addPassword keeps a password saved by the task for the rest of it.
func (p *profile) addPassword(pw string) {
	if b := &p.cfg.PasswordBook; pw != "" && !slices.Contains(b.Passwords, pw) {
		b.Passwords = append(b.Passwords, pw)
	}
}

type job struct {
	set     archive.Set
	dest    string
	runner  *engine.Runner
	prof    *profile
	plan    engine.Plan
	status  jobStatus
	stage   string // already translated
	pct     int
	err     string
	deleted bool
	outputs []string
	open    widget.Clickable
}

// tasks is a sequential extraction queue.
type tasks struct {
	st   *state
	host *modalHost
	mu   sync.Mutex
	jobs []*job
	busy bool
	list widget.List

	// onNext starts continuous extraction of an archive a job left behind
	// (engine.Result.Next) under the profile of the task it comes from; it
	// runs on the UI goroutine. nil: queue it right away.
	onNext func(path string, prof *profile)
	chain  map[string]int // archive path → continuous extraction depth

	ctx    context.Context
	stop   context.CancelFunc
	worker sync.WaitGroup
}

func newTasks(st *state, host *modalHost) *tasks {
	t := &tasks{st: st, host: host, chain: map[string]int{}}
	t.ctx, t.stop = context.WithCancel(context.Background())
	t.list.Axis = layout.Vertical
	return t
}

// Add queues archives for extraction under prof, without a preview. dest ""
// means next to each archive.
func (t *tasks) Add(paths []string, prof *profile, dest string) {
	var files []string
	for _, p := range paths {
		switch st, err := os.Stat(p); {
		case err != nil:
			slog.Warn("skipped: cannot read the file", "path", p, "err", err)
		case st.IsDir():
			slog.Info("skipped: a folder", "path", p)
		default:
			files = append(files, p)
		}
	}
	sets := archive.Resolve(files)
	plans := make([]engine.Plan, len(sets))
	for i := range plans {
		del, cont := prof.del, prof.cont
		plans[i] = engine.Plan{DeleteOriginal: &del, Continue: &cont}
	}
	t.AddPlanned(sets, plans, prof, dest)
}

// AddItems queues the planner's items, one batch per profile.
func (t *tasks) AddItems(items []*planItem, dest string, opt batchOptions) {
	sets, plans := jobsFor(items, opt)
	var profs []*profile
	for _, it := range items {
		if !slices.Contains(profs, it.prof) {
			profs = append(profs, it.prof)
		}
	}
	for _, prof := range profs {
		var s []archive.Set
		var pl []engine.Plan
		for i, it := range items {
			if it.prof == prof {
				s, pl = append(s, sets[i]), append(pl, plans[i])
			}
		}
		t.AddPlanned(s, pl, prof, dest)
	}
}

// AddPlanned queues archive sets under prof with choices made in the planner
// (plans may be nil). UI goroutine.
func (t *tasks) AddPlanned(sets []archive.Set, plans []engine.Plan, prof *profile, dest string) {
	if len(sets) == 0 {
		slog.Info("nothing to queue")
		return
	}
	slog.Info("jobs queued", "count", len(sets), "dest", dest, "rule", prof.rule,
		"deleteOriginal", prof.del, "continuous", prof.cont)
	// One runner per batch: "apply to all" conflict answers stay in the batch.
	r := engine.NewRunner(engine.Options{Config: prof.cfg.Clone(), Rule: prof.rule, DestDir: dest, Prompter: t.host,
		SavePassword: t.savePassword(prof)})
	t.mu.Lock()
	for i, s := range sets {
		d := dest
		if d == "" {
			d = filepath.Dir(s.First)
		}
		j := &job{set: s, dest: d, runner: r, prof: prof}
		if plans != nil {
			j.plan = plans[i]
		}
		t.jobs = append(t.jobs, j)
	}
	start := !t.busy
	t.busy = true
	t.mu.Unlock()
	if start {
		t.worker.Add(1)
		go t.work()
	}
	t.st.invalidate()
}

// savePassword is engine.Options.SavePassword for jobs run under prof: it
// keeps a password that worked for the rest of the task and in the settings.
func (t *tasks) savePassword(prof *profile) func(pw string) {
	return func(pw string) {
		t.st.post(func() {
			prof.addPassword(pw)
			t.st.addPassword(pw)
		})
	}
}

func (t *tasks) next() *job {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ctx.Err() != nil {
		t.busy = false
		return nil
	}
	for _, j := range t.jobs {
		if j.status == jobPending {
			j.status = jobRunning
			return j
		}
	}
	t.busy = false
	return nil
}

func (t *tasks) work() {
	defer t.worker.Done()
	slog.Debug("task worker started")
	defer slog.Debug("task worker stopped")
	for j := t.next(); j != nil; j = t.next() {
		res, err := j.runner.RunPlan(t.ctx, j.set, j.plan, func(stage string, pct int) {
			t.mu.Lock()
			j.stage, j.pct = stage, pct
			t.mu.Unlock()
			t.st.invalidate()
		})
		t.finish(j, res, err)
	}
	t.st.invalidate()
}

// finish records the outcome of job j and starts its continuous extraction.
func (t *tasks) finish(j *job, res engine.Result, err error) {
	if err == nil && res.Next != "" {
		// posted before the job is marked done: progress never sees the job
		// done without its follow-up still queued (see state.queued)
		t.follow(j, res.Next)
	}
	t.mu.Lock()
	switch {
	case errors.Is(err, engine.ErrCanceled), errors.Is(err, context.Canceled):
		slog.Info("job canceled", "archive", j.set.First)
		j.status = jobCanceled
	case err != nil:
		slog.Error("job failed", "archive", j.set.First, "err", err)
		j.status, j.err = jobFailed, err.Error()
	default:
		slog.Info("job done", "archive", j.set.First, "outputs", res.Outputs, "deleted", res.Deleted)
		j.status, j.pct, j.outputs, j.deleted = jobDone, 100, res.Outputs, res.Deleted
	}
	t.mu.Unlock()
	t.st.invalidate()
}

// maxChain limits continuous extraction, as a guard against archives that
// (indirectly) contain themselves.
const maxChain = 8

// follow starts continuous extraction of next, left behind by job j.
func (t *tasks) follow(j *job, next string) {
	t.mu.Lock()
	depth := t.chain[j.set.First] + 1
	if depth <= maxChain {
		t.chain[next] = depth
	}
	t.mu.Unlock()
	if depth > maxChain {
		slog.Warn("continuous extraction stopped: too deep", "next", next, "max", maxChain)
		return
	}
	slog.Info("continuous extraction", "from", j.set.First, "next", next, "depth", depth)
	t.st.post(func() {
		prof := j.prof.next(j.plan)
		if t.onNext != nil {
			t.onNext(next, prof)
		} else {
			t.Add([]string{next}, prof, "")
		}
	})
}

// shutdown cancels running work (killing 7z), answers open dialogs with
// "cancel" and waits until the worker has stopped. The wait has no time
// limit: the process exits right after, and exiting while results are being
// moved into place would leave them half there, half in the hidden staging
// directory; staging directories are also cleaned up completely.
func (t *tasks) shutdown() {
	slog.Debug("tasks shutting down")
	t.stop()
	t.host.closeAll()
	t.worker.Wait()
}

// progress is summary for closing the task window: finished means every job
// ended and the callbacks they posted (continuous extraction, saved
// passwords) ran. started: jobs were queued at all.
func (t *tasks) progress(started bool) (done, total, failed int, finished bool) {
	done, total, failed, busy := t.summary()
	// read after summary: a callback posted by a job is counted before the
	// job is marked done under t.mu, so it is seen here
	finished = started && !busy && done == total && t.st.queued.Load() == 0
	return done, total, failed, finished
}

// summary returns (finished, total, failed, busy).
func (t *tasks) summary() (done, total, failed int, busy bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, j := range t.jobs {
		if j.status >= jobDone {
			done++
		}
		if j.status == jobFailed {
			failed++
		}
	}
	return done, len(t.jobs), failed, t.busy
}

func (t *tasks) clearFinished() {
	t.mu.Lock()
	defer t.mu.Unlock()
	var keep []*job
	for _, j := range t.jobs {
		if j.status < jobDone {
			keep = append(keep, j)
		}
	}
	t.jobs = keep
}

func (t *tasks) snapshot() []*job {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*job(nil), t.jobs...)
}

// Layout draws the jobs as a scrolling list (task window).
func (t *tasks) Layout(gtx C, th *Theme) D {
	jobs := t.snapshot()
	return th.list(gtx, &t.list, len(jobs), func(gtx C, i int) D {
		return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D { return t.row(gtx, th, jobs[i]) })
	})
}

func (t *tasks) statusText(j *job) string {
	switch j.status {
	case jobPending:
		return T("Waiting")
	case jobRunning:
		if j.stage == "" {
			return T("Starting")
		}
		return j.stage
	case jobDone:
		if j.deleted {
			return T("Done · original deleted")
		}
		return T("Done")
	case jobCanceled:
		return T("Canceled")
	default:
		return T("Failed")
	}
}

func (t *tasks) row(gtx C, th *Theme, j *job) D {
	t.mu.Lock()
	status, pct, errMsg, outputs, dest := j.status, j.pct, j.err, j.outputs, j.dest
	text := t.statusText(j)
	t.mu.Unlock()

	if j.open.Clicked(gtx) {
		target := dest
		if len(outputs) == 1 {
			if st, err := os.Stat(outputs[0]); err == nil && st.IsDir() {
				target = outputs[0]
			}
		}
		go winx.OpenURL(target)
	}

	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return surface(gtx, colSurface, colBorder, 8, layout.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return col(gtx,
			layout.Rigid(func(gtx C) D {
				return row(gtx,
					layout.Rigid(func(gtx C) D {
						switch status {
						case jobDone:
							return icon(gtx, icOK, colSuccess, 18)
						case jobFailed:
							return icon(gtx, icErr, colDanger, 18)
						default:
							return icon(gtx, icArchive, colFaint, 18)
						}
					}),
					hgap(10),
					layout.Flexed(1, func(gtx C) D {
						l := th.Body(filepath.Base(j.set.First))
						l.MaxLines = 1
						return l.Layout(gtx)
					}),
					hgap(10),
					layout.Rigid(func(gtx C) D {
						c := colMuted
						switch status {
						case jobDone:
							c = colSuccess
						case jobFailed:
							c = colDanger
						}
						return th.Text(12.5, c, text).Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D {
						if status != jobDone {
							return D{}
						}
						return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D {
							return th.Button(gtx, &j.open, btnGhost, T("Open"))
						})
					}),
				)
			}),
			layout.Rigid(func(gtx C) D {
				if status != jobRunning {
					return D{}
				}
				return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D { return Progress(gtx, pct, colAccent) })
			}),
			layout.Rigid(func(gtx C) D {
				if errMsg == "" {
					return D{}
				}
				return layout.Inset{Top: 8, Left: 28}.Layout(gtx, th.Text(12.5, colDanger, errMsg).Layout)
			}),
		)
	})
}
