package ui

import (
	"path/filepath"
	"slices"
	"testing"

	"gioui.org/app"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
)

// testTaskWindow is a task window's queue with its only job running on the
// worker, which the tests play.
func testTaskWindow(t *testing.T) (*state, *tasks, *job, string) {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load(filepath.Join(dir, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	st := &state{cfg: cfg, win: new(app.Window), posted: make(chan func(), 4)}
	q := newTasks(st, nil)
	outer := filepath.Join(dir, "outer.tar.gz")
	j := &job{set: archive.Set{First: outer, Volumes: []string{outer}}, dest: dir,
		prof: newProfile(cfg, config.RuleHere), status: jobRunning}
	q.jobs, q.busy = []*job{j}, true
	return st, q, j, dir
}

// The task window closes itself in the frame that sees everything done
// (RunTask: drain the posted callbacks, then read progress). A continuous
// extraction posted by the worker between those two steps is not run yet,
// yet must keep the window open.
func TestAutoCloseWaitsForContinuousExtraction(t *testing.T) {
	st, q, j, dir := testTaskWindow(t)
	var followed []string
	q.onNext = func(path string, _ *profile) { followed = append(followed, path) }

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
	if _, _, _, finished := q.progress(true); finished {
		t.Errorf("window closes with the continuous extraction of %s still posted (run: %v)", inner, followed)
	}

	// the next frame runs it
	st.drain()
	if len(followed) != 1 || followed[0] != inner {
		t.Errorf("followed %v", followed)
	}
	// nothing was queued for it (onNext above adds no job): the window may
	// close now
	if _, _, _, finished := q.progress(true); !finished {
		t.Error("not finished after the continuous extraction was handled")
	}
}

// Same for a password the job saved: the window must not close before it is
// written to the settings.
func TestAutoCloseWaitsForSavedPassword(t *testing.T) {
	st, q, j, _ := testTaskWindow(t)

	st.drain() // frame, part 1

	// the worker: extraction succeeds with a password to save, the job ends
	q.savePassword(j.prof)("secret")
	q.finish(j, engine.Result{}, nil)
	if q.next() != nil {
		t.Fatal("unexpected job")
	}

	// frame, part 2
	if _, _, _, finished := q.progress(true); finished {
		t.Error("window closes before the saved password is written")
	}

	st.drain()
	if !slices.Contains(st.cfg.PasswordBook.Passwords, "secret") ||
		!slices.Contains(j.prof.cfg.PasswordBook.Passwords, "secret") {
		t.Errorf("password not kept: settings %v, task %v",
			st.cfg.PasswordBook.Passwords, j.prof.cfg.PasswordBook.Passwords)
	}
	if _, _, _, finished := q.progress(true); !finished {
		t.Error("not finished after the password was saved")
	}
}
