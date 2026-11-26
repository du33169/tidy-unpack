package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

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

type job struct {
	set     archive.Set
	dest    string
	runner  *engine.Runner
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
	// (engine.Result.Next) as a new, complete command under the global rule;
	// it runs on the UI goroutine. nil: queue it right away.
	onNext func(path string)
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

// Add queues archives for extraction under the given rule. dest "" means
// next to each archive.
func (t *tasks) Add(paths []string, rule config.Rule, dest string) {
	var files []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			files = append(files, p)
		}
	}
	t.AddPlanned(archive.Resolve(files), nil, rule, dest)
}

// AddPlanned queues archive sets with choices made in the planner (plans may
// be nil).
func (t *tasks) AddPlanned(sets []archive.Set, plans []engine.Plan, rule config.Rule, dest string) {
	if len(sets) == 0 {
		return
	}
	// One runner per batch: "apply to all" conflict answers stay in the batch.
	r := engine.NewRunner(engine.Options{Config: t.st.cfg.Clone(), Rule: rule, DestDir: dest, Prompter: t.host,
		SavePassword: func(pw string) { t.st.post(func() { t.st.addPassword(pw) }) }})
	t.mu.Lock()
	for i, s := range sets {
		d := dest
		if d == "" {
			d = filepath.Dir(s.First)
		}
		j := &job{set: s, dest: d, runner: r}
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
	for j := t.next(); j != nil; j = t.next() {
		res, err := j.runner.RunPlan(t.ctx, j.set, j.plan, func(stage string, pct int) {
			t.mu.Lock()
			j.stage, j.pct = stage, pct
			t.mu.Unlock()
			t.st.invalidate()
		})
		if err == nil && res.Next != "" {
			// posted before the job is marked done, so a window that closes
			// when everything is done sees the follow-up first
			t.follow(j, res.Next)
		}
		t.mu.Lock()
		switch {
		case errors.Is(err, engine.ErrCanceled), errors.Is(err, context.Canceled):
			j.status = jobCanceled
		case err != nil:
			j.status, j.err = jobFailed, err.Error()
		default:
			j.status, j.pct, j.outputs, j.deleted = jobDone, 100, res.Outputs, res.Deleted
		}
		t.mu.Unlock()
		t.st.invalidate()
	}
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
		return
	}
	t.st.post(func() {
		if t.onNext != nil {
			t.onNext(next)
		} else {
			t.Add([]string{next}, t.st.cfg.Rule.Global, "")
		}
	})
}

// shutdown cancels running work (killing 7z), answers open dialogs with
// "cancel" and waits a little for staging directories to be cleaned up.
func (t *tasks) shutdown() {
	t.stop()
	t.host.closeAll()
	done := make(chan struct{})
	go func() { t.worker.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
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
