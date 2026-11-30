package ui

import (
	"path/filepath"
	"testing"

	"gioui.org/app"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
)

// The task window closes itself in the frame that sees everything done
// (RunTask: drain the posted callbacks, then read summary). A continuous
// extraction posted by the worker between those two steps is not run yet,
// yet must keep the window open.
func TestAutoCloseWaitsForContinuousExtraction(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(filepath.Join(dir, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	st := &state{cfg: cfg, win: new(app.Window), posted: make(chan func(), 4)}
	q := newTasks(st, nil)
	var followed []string
	q.onNext = func(path string, _ *profile) { followed = append(followed, path) }

	// the worker is running the task's only job
	outer := filepath.Join(dir, "outer.tar.gz")
	j := &job{set: archive.Set{First: outer, Volumes: []string{outer}}, dest: dir,
		prof: newProfile(cfg, config.RuleHere), status: jobRunning}
	q.jobs, q.busy = []*job{j}, true
	started := true

	// frame, part 1: the callbacks posted so far are run (none)
	st.drain()

	// the worker, in between: the job ends leaving inner.tar behind, then
	// the queue finds nothing else to do
	inner := filepath.Join(dir, "outer.tar")
	q.finish(j, engine.Result{Outputs: []string{inner}, Next: inner}, nil)
	if q.next() != nil {
		t.Fatal("unexpected job")
	}

	// frame, part 2: RunTask's auto close condition
	done, total, failed, busy := q.summary()
	finished := started && !busy && done == total
	if finished && failed == 0 && total > 0 {
		t.Errorf("window closes with the continuous extraction of %s still posted (run: %v)", inner, followed)
	}

	// the next frame runs it
	st.drain()
	if len(followed) != 1 || followed[0] != inner {
		t.Errorf("followed %v", followed)
	}
	// nothing was queued for it (onNext above adds no job): the window may
	// close now
	if _, _, _, busy := q.summary(); busy {
		t.Error("still busy after the continuous extraction was handled")
	}
}
