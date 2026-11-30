package ui

import (
	"os"
	"path/filepath"
	"testing"

	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
	"tidyunpack/internal/sevenzip"
)

// testPlanner is the home page's planner, whose listings never run: they wait
// for a 7z slot until the planner is closed.
func testPlanner(t *testing.T) (*state, *planner, func(name string) string) {
	st, h, file := testHome(t)
	return st, h.planner, file
}

func testHome(t *testing.T) (*state, *home, func(name string) string) {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Load(filepath.Join(dir, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	st := &state{cfg: cfg, posted: make(chan func(), 4)}
	h := newHome(st, newTasks(st, nil), nil)
	p := h.planner
	p.busySlot <- struct{}{}
	p.busySlot <- struct{}{}
	t.Cleanup(p.close)
	file := func(name string) string {
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	return st, h, file
}

// The settings are read when the first archive is added to the empty
// preview, by any way of adding it, and kept until the preview is empty again.
func TestPlannerSessionProfile(t *testing.T) {
	st, p, file := testPlanner(t)
	st.cfg.Rule.Global = config.RuleParent // changed after the planner was made
	p.Add([]string{file("a.zip")})
	if got := p.items[0].prof.rule; got != config.RuleParent {
		t.Fatalf("first archive: rule %q", got)
	}
	st.cfg.Rule.Global = config.RuleHere
	st.cfg.Behavior.DeleteArchiveAfterExtract = true
	p.Add([]string{file("b.zip")})
	if p.items[1].prof != p.items[0].prof || p.items[1].prof.del {
		t.Fatalf("second archive: %+v, not the preview's profile", *p.items[1].prof)
	}
	p.close()
	p.Add([]string{file("c.zip")})
	if prof := p.items[0].prof; prof.rule != config.RuleHere || !prof.del || !p.del.Value {
		t.Fatalf("after clearing: %+v, delete box %v", *prof, p.del.Value)
	}
}

// Changing the settings does not change the profile's snapshot.
func TestProfileSnapshot(t *testing.T) {
	st, _, _ := testPlanner(t)
	st.cfg.Rule.PerType.SingleFile = config.ActParent
	prof := newProfile(st.cfg, config.RulePerType)
	st.cfg.Rule.PerType.SingleFile = config.ActHere
	st.cfg.PasswordBook.Passwords = append(st.cfg.PasswordBook.Passwords, "late")
	if got := prof.cfg.Resolve(prof.rule, config.ShapeSingleFile); got != config.ActParent {
		t.Errorf("per-type action %q", got)
	}
	if len(prof.cfg.PasswordBook.Passwords) != 0 {
		t.Errorf("password book %q", prof.cfg.PasswordBook.Passwords)
	}
}

// The initial layout comes from the item's profile, not the current settings.
func TestPlannerLayoutFromProfile(t *testing.T) {
	st, p, _ := testPlanner(t)
	prof := newProfile(st.cfg, config.RuleParent)
	st.cfg.Rule.Global = config.RuleHere
	an, err := engine.FromEntries([]sevenzip.Entry{{Path: "a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	it := &planItem{name: "a", prof: prof, src: newTreeView(), res: newTreeView()}
	p.inspected(it, an, sevenzip.Listing{}, nil)
	if want := engine.KeepFor(config.ActParent, len(an.Chain)); !it.keep().Equal(want) || it.mode != planMode(config.ActParent) {
		t.Errorf("keep %+v, mode %q", it.keep(), it.mode)
	}
}

// Continuous extraction keeps its task's settings and batch options, also
// when it goes to the preview, whatever the settings are now.
func TestContinuousKeepsProfile(t *testing.T) {
	st, h, file := testHome(t)
	p := h.planner
	task := newProfile(st.cfg, config.RuleAsk)
	del, cont := true, true
	next := task.next(engine.Plan{DeleteOriginal: &del, Continue: &cont})
	if next.cfg != task.cfg || next.rule != config.RuleAsk || !next.del || !next.cont {
		t.Fatalf("next profile %+v", *next)
	}
	st.cfg.Rule.Global = config.RuleHere
	st.cfg.Behavior.DeleteArchiveAfterExtract = false
	p.Add([]string{file("picked.zip")}) // the user's own preview session
	h.tasks.onNext(file("inner.zip"), next)
	if len(p.items) != 2 || p.items[1].prof != next || p.items[0].prof.rule != config.RuleHere {
		t.Fatalf("items %d, inner profile %+v", len(p.items), *p.items[len(p.items)-1].prof)
	}
	// the task's own option applies when the checkbox is hidden
	_, plans := jobsFor(p.items, batchOptions{})
	if *plans[1].Continue != true || *plans[0].Continue != st.cfg.Behavior.ExtractNestedArchives {
		t.Errorf("continue %v, %v", *plans[0].Continue, *plans[1].Continue)
	}
}
