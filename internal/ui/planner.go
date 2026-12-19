package ui

import (
	"context"
	"errors"
	"image/color"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/engine"
	"tidyunpack/internal/fsutil"
	"tidyunpack/internal/sevenzip"
)

// The planner previews archives before extraction: it lists each archive
// with 7z (no extraction), shows the content tree with checkboxes on the
// wrapper levels, a mode switch, and a tree of the result at the actual
// destination. It is shared by the home page and the "choose" window.

// planMode is a config.Action offered for the archive's content shape (the
// same choices, names and meaning as in the settings, without "ask"), or
// modeCustom for a hand-picked set of levels. There is no "Auto" mode here:
// the auto extraction rule only picks the initial selection.
type planMode string

const modeCustom planMode = "custom"

// planModes lists the modes for an analysed archive (nil: not read yet).
func planModes(an *engine.Analysis) []planMode {
	shape := config.ShapeMultiple // parent / here / custom: offered for every shape
	if an != nil {
		shape = an.Shape
	}
	var ms []planMode
	for _, a := range config.ActionsFor(shape) {
		if a != config.ActAsk {
			ms = append(ms, planMode(a))
		}
	}
	return append(ms, modeCustom)
}

func modeKeep(m planMode, an *engine.Analysis) (engine.Keep, bool) {
	a := config.Action(m)
	if an == nil || m == modeCustom || a == config.ActAsk || !config.ValidAction(an.Shape, a) {
		return engine.Keep{}, false
	}
	return engine.KeepFor(a, len(an.Chain)), true
}

// matchMode names a Keep; prefer keeps the current mode if it still matches.
func matchMode(k engine.Keep, an *engine.Analysis, prefer planMode) planMode {
	for _, m := range append([]planMode{prefer}, planModes(an)...) {
		if mk, ok := modeKeep(m, an); ok && mk.Equal(k) {
			return m
		}
	}
	return modeCustom
}

// modeLabel is the English label of a mode (translate with T).
func modeLabel(m planMode, an *engine.Analysis) string {
	if m == modeCustom {
		return M("Custom")
	}
	return config.ActionLabel(config.Action(m))
}

type planItem struct {
	set  archive.Set
	name string   // archive base name = name of the archive-name folder
	prof *profile // the settings and rule of its task

	cancel  context.CancelFunc // stops the listing or the password check
	loading bool
	err     string
	locked  bool // encrypted listing: needs a password
	listing sevenzip.Listing

	// password is the archive's password: found in the password book, typed
	// and checked, or typed for a format that cannot be checked quickly
	// (unverified). "" = none yet.
	password   string
	typed      bool   // password was typed by the user
	unverified bool   // password could not be checked before extraction
	checking   bool   // a password check is running
	tryingBook bool   // ... with the passwords of the password book
	bookTried  bool   // the password book was tried automatically, none of it works
	checkErr   bool   // the typed password could not be checked (not a wrong password): taken unverified
	pwErr      string // the typed password is wrong, or could not be checked

	an      *engine.Analysis
	mode    planMode
	checks  []widget.Bool // 0 = archive-name level, i+1 = Chain[i]
	srcRoot *engine.Node  // virtual node named after the archive
	level   map[*engine.Node]int
	src     *treeView
	res     *treeView

	resKey    string
	resRoot   *engine.Node
	resBadges map[*engine.Node]badgeKind

	sel, remove, unlock widget.Clickable
	in                  passwordInput // password field under the name
}

// encrypted reports whether extracting the item takes a password.
func (it *planItem) encrypted() bool {
	return it.locked || it.an != nil && it.an.Encrypted
}

// needsPassword reports whether the item is encrypted and has no usable
// password yet; extraction waits for it.
func (it *planItem) needsPassword() bool {
	return it.checking || it.loading && it.typed || it.encrypted() && (it.locked || it.password == "")
}

// showField reports whether the password field is shown under the name.
func (it *planItem) showField() bool {
	return !it.loading && it.encrypted() && (it.locked || it.password == "" || it.unverified)
}

func (it *planItem) keep() engine.Keep {
	k := engine.Keep{Archive: it.checks[0].Value, Levels: make([]bool, len(it.checks)-1)}
	for i := range k.Levels {
		k.Levels[i] = it.checks[i+1].Value
	}
	return k
}

// continues reports whether extracting it with the current layout triggers
// continuous extraction: the content is a single archive file
// (archive.IsNested) put directly in the destination, without a folder.
func (it *planItem) continues() bool {
	if it.an == nil || it.an.Shape != config.ShapeSingleFile ||
		len(it.keep().Components(it.name, it.an.Chain)) > 0 {
		return false
	}
	p := engine.Payload(*it.an)
	return p != nil && len(p.Children) == 1 && !p.Children[0].Dir && archive.IsNested(p.Children[0].Name)
}

// anyContinues reports whether the continuous extraction checkbox applies.
func (p *planner) anyContinues() bool {
	return slices.ContainsFunc(p.items, (*planItem).continues)
}

func (it *planItem) setKeep(k engine.Keep) {
	it.checks[0].Value = k.Archive
	for i, v := range k.Levels {
		it.checks[i+1].Value = v
	}
}

type planner struct {
	st *state
	// session makes the profile of the archives the user adds (picked or
	// dropped): taken once, by the first of them, and kept until the preview
	// is empty again. Continuous extraction adds archives with their own.
	session func() *profile
	added   *profile // nil until the user adds an archive to this preview
	items   []*planItem
	cur     int
	dest    string // "" = next to each archive

	mode     widget.Enum
	del      widget.Bool
	cont     widget.Bool // continuous extraction for this batch
	files    widget.List
	busySlot chan struct{} // limits concurrent 7z listings

	add, clear, applyAll, chooseDest, resetDest, extract widget.Clickable

	// onExtract receives the items to extract; the planner is cleared after.
	onExtract func(items []*planItem, dest string, opt batchOptions)
	compact   bool // hide the add / clear buttons (choose window)
}

func newPlanner(st *state, session func() *profile) *planner {
	p := &planner{st: st, session: session, busySlot: make(chan struct{}, 2)}
	p.files.Axis = layout.Vertical
	return p
}

// batchOptions are the planner's per-batch checkboxes.
type batchOptions struct {
	DeleteOriginal bool
	Continue       *bool // nil: the checkbox is hidden, each task's own setting
}

func (p *planner) empty() bool { return len(p.items) == 0 }

// Add queues archives the user picked or dropped for preview (UI goroutine).
func (p *planner) Add(paths []string) {
	prof := p.added
	if prof == nil {
		prof = p.session()
	}
	if p.addWith(paths, prof) {
		p.added = prof
	}
}

// addWith queues archives for preview under prof and reports whether any was
// added (UI goroutine).
func (p *planner) addWith(paths []string, prof *profile) bool {
	var files []string
	for _, f := range paths {
		if fsutil.IsFile(f) {
			files = append(files, f)
		}
	}
	seen := map[string]bool{}
	for _, it := range p.items {
		seen[strings.ToLower(it.set.First)] = true
	}
	added := false
	for _, s := range archive.Resolve(files) {
		if seen[strings.ToLower(s.First)] {
			continue
		}
		seen[strings.ToLower(s.First)] = true
		if len(p.items) == 0 { // the batch options start from the first task's
			p.del.Value, p.cont.Value = prof.del, prof.cont
		}
		it := &planItem{set: s, name: archive.BaseName(s.First), prof: prof, src: newTreeView(), res: newTreeView()}
		it.in.init()
		p.items = append(p.items, it)
		p.inspect(it)
		added = true
	}
	return added
}

// restart cancels the item's running listing or password check and returns
// the context of the next one.
func (it *planItem) restart() context.Context {
	if it.cancel != nil {
		it.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	it.cancel, it.checking, it.tryingBook = cancel, false, false
	return ctx
}

// inspect lists the archive (with it.password, if any). Without a password,
// encrypted names are looked for in the password book.
func (p *planner) inspect(it *planItem) {
	ctx := it.restart()
	it.loading, it.err, it.locked = true, "", false
	cfg, set, pw := it.prof.cfg.Clone(), it.set, it.password
	exe := cfg.Integration.SevenZipPath
	go func() {
		inspect := func(pw string) (engine.Analysis, sevenzip.Listing, error) {
			select {
			case p.busySlot <- struct{}{}:
				defer func() { <-p.busySlot }()
			case <-ctx.Done():
				return engine.Analysis{}, sevenzip.Listing{}, ctx.Err()
			}
			return engine.Inspect(ctx, exe, set, pw)
		}
		an, listing, err := inspect(pw)
		bookTried := false
		if b := cfg.PasswordBook; errors.Is(err, sevenzip.ErrPassword) && pw == "" && // encrypted names
			b.AutoTry() && len(b.Passwords) > 0 && listing.Testable() {
			if found, ferr := engine.FindPassword(ctx, exe, set.First, listing, b); ferr == nil {
				pw = found
				an, _, err = inspect(pw)
			} else {
				bookTried = true
			}
		}
		if ctx.Err() != nil {
			return
		}
		p.st.post(func() {
			if ctx.Err() != nil { // removed, extracted or re-read meanwhile
				return
			}
			if err == nil && pw != it.password { // from the password book
				it.password, it.typed = pw, false
			}
			if bookTried {
				it.bookTried = true
			}
			p.inspected(it, an, listing, err)
		})
	}()
}

// wrongPasswordText is the hint for err, a sevenzip.ErrPassword: when 7z
// cannot tell a wrong password from damaged data it mentions both.
func wrongPasswordText(err error) string {
	if errors.Is(err, sevenzip.ErrPasswordOrData) {
		return T("The password may be wrong, or the archive data may be damaged.")
	}
	return T("Wrong password, please try again.")
}

func (p *planner) inspected(it *planItem, an engine.Analysis, listing sevenzip.Listing, err error) {
	it.loading = false
	switch {
	case errors.Is(err, sevenzip.ErrPassword):
		it.locked = true
		if it.password != "" {
			slog.Info("preview: the password does not open the archive", "archive", it.set.First, "maybeDamaged", errors.Is(err, sevenzip.ErrPasswordOrData))
			it.pwErr = wrongPasswordText(err)
		} else {
			slog.Info("preview: the names are encrypted, password needed", "archive", it.set.First)
		}
		it.password, it.typed = "", false
		return
	case err != nil:
		slog.Error("preview: cannot list the archive", "archive", it.set.First, "err", err)
		it.err = err.Error()
		return
	}
	it.listing, it.pwErr = listing, ""
	// readable names but encrypted content: look for the password in the
	// book while the preview is shown
	book := it.prof.cfg.PasswordBook
	if an.Encrypted && it.password == "" && book.AutoTry() && len(book.Passwords) > 0 && listing.Testable() {
		p.check(it, book.Passwords, false)
	}
	it.an = &an
	it.srcRoot = &engine.Node{Name: it.name, Dir: true, Children: an.Root.Children}
	it.level = map[*engine.Node]int{it.srcRoot: 0}
	it.checks = make([]widget.Bool, 1+len(an.Chain))
	it.src.expand(it.srcRoot)
	n := an.Root
	for i := range an.Chain {
		n = n.Children[0]
		it.level[n] = i + 1
		it.src.expand(n)
	}
	act := it.prof.cfg.Resolve(it.prof.rule, an.Shape)
	if act == config.ActAsk {
		act = config.DefaultAction(an.Shape)
	}
	k := engine.KeepFor(act, len(an.Chain))
	it.setKeep(k)
	it.mode = matchMode(k, &an, planMode(act))
	slog.Info("preview: archive listed", "archive", it.set.First, "shape", an.Shape.String(),
		"chain", an.Chain, "encrypted", an.Encrypted, "action", act)
}

// check tests passwords on an archive whose names could be read (it.listing
// is Testable) and keeps the one that works: from the password book, or the
// one the user typed (typed), whose failure is then reported.
func (p *planner) check(it *planItem, passwords []string, typed bool) {
	ctx := it.restart()
	it.checking, it.tryingBook, it.pwErr = true, !typed, ""
	if typed && it.checkErr { // checked again: drop the password taken unchecked
		it.password, it.typed, it.unverified, it.checkErr = "", false, false, false
	}
	exe, set, listing := it.prof.cfg.Integration.SevenZipPath, it.set, it.listing
	n := it.prof.cfg.PasswordBook.MaxConcurrency
	go func() {
		found, err := sevenzip.FindPassword(ctx, exe, set.First, listing, passwords, n)
		if ctx.Err() != nil {
			return
		}
		p.st.post(func() {
			if ctx.Err() != nil {
				return
			}
			it.checking, it.tryingBook = false, false
			switch {
			case err == nil:
				slog.Info("preview: password works", "archive", set.First, "typed", typed)
				it.password, it.typed, it.unverified = found, typed, false
			case !typed:
				it.bookTried = true
			case errors.Is(err, sevenzip.ErrPassword):
				slog.Info("preview: typed password is wrong", "archive", set.First)
				it.pwErr = wrongPasswordText(err)
			default:
				// a damaged archive or 7z failing: extraction checks the
				// password and reports what is wrong
				slog.Warn("preview: cannot check the typed password, taking it unchecked", "archive", set.First, "err", err)
				it.password, it.typed, it.unverified, it.checkErr = passwords[0], true, true, true
			}
		})
	}()
}

// submitPassword handles the password typed under the name of an encrypted
// archive: it is checked by listing the encrypted names, or by testing an
// entry. Formats that cannot be tested quickly take it unchecked, as typed.
func (p *planner) submitPassword(it *planItem, submit bool) {
	pw := it.in.text()
	switch {
	case it.locked:
		if submit && pw != "" {
			it.password, it.typed, it.pwErr = pw, true, ""
			p.inspect(it)
		}
	case !it.listing.Testable():
		slog.Debug("preview: password taken unchecked, the format cannot be tested quickly", "archive", it.set.First)
		it.password, it.typed, it.unverified = pw, pw != "", true
	case submit && pw != "":
		p.check(it, []string{pw}, true)
	case it.checkErr: // edited after it was taken unchecked: Enter checks it again
		it.password, it.typed, it.unverified, it.checkErr = "", false, false, false
	}
}

func (p *planner) removeAt(i int) {
	if c := p.items[i].cancel; c != nil {
		c()
	}
	p.items = append(p.items[:i], p.items[i+1:]...)
	if p.cur >= len(p.items) {
		p.cur = max(0, len(p.items)-1)
	}
	if len(p.items) == 0 { // the next archive the user adds reads the settings again
		p.added = nil
	}
}

// close cancels running listings.
func (p *planner) close() {
	for len(p.items) > 0 {
		p.removeAt(0)
	}
}

func (p *planner) selected() *planItem {
	if p.cur < len(p.items) {
		return p.items[p.cur]
	}
	return nil
}

func (p *planner) target(it *planItem) string {
	if p.dest != "" {
		return p.dest
	}
	return filepath.Dir(it.set.First)
}

func (p *planner) pickFiles() {
	var exts []string
	for _, e := range archive.MenuExtensions {
		exts = append(exts, "*"+e)
	}
	exts = append(exts, "*.part*.rar", "*.r00", "*.z01", "*.0??")
	go func() {
		files, err := zenity.SelectFileMultiple(zenity.Title(T("Select archives")),
			zenity.FileFilters{
				{Name: T("Archives"), Patterns: exts, CaseFold: true},
				{Name: T("All files"), Patterns: []string{"*.*"}},
			})
		logPick("archives", err)
		if err == nil && len(files) > 0 {
			slog.Info("archives picked", "files", files)
			p.st.post(func() { p.Add(files) })
		}
	}()
}

func (p *planner) pickDest() {
	start := p.dest
	if it := p.selected(); start == "" && it != nil {
		start = filepath.Dir(it.set.First)
	}
	go func() {
		opts := []zenity.Option{zenity.Title(T("Extract to…")), zenity.Directory()}
		if start != "" {
			opts = append(opts, zenity.Filename(start+`\`))
		}
		dir, err := zenity.SelectFile(opts...)
		logPick("destination", err)
		if err == nil && dir != "" {
			slog.Info("destination picked", "dir", dir)
			p.st.post(func() { p.dest = dir })
		}
	}()
}

// update handles all input before anything is drawn, so every view of the
// state (checkboxes, both trees, the target line) changes in the same frame.
func (p *planner) update(gtx C) {
	for i := 0; i < len(p.items); i++ {
		it := p.items[i]
		if it.remove.Clicked(gtx) {
			p.removeAt(i)
			i--
			continue
		}
		if it.sel.Clicked(gtx) {
			p.cur = i
		}
	}
	if p.add.Clicked(gtx) {
		p.pickFiles()
	}
	if p.clear.Clicked(gtx) {
		p.close()
	}
	if p.chooseDest.Clicked(gtx) {
		p.pickDest()
	}
	if p.resetDest.Clicked(gtx) {
		p.dest = ""
	}
	for _, it := range p.items {
		if !it.showField() {
			continue
		}
		book := it.prof.cfg.PasswordBook
		// offered once the automatic tries are over (the list then says
		// they were tried)
		var choices []string
		if book.InUse() && !it.tryingBook {
			choices = book.Passwords
		}
		it.in.setChoices(choices)
		it.in.trying, it.in.tried = it.tryingBook, it.bookTried
		submit, changed := it.in.update(gtx)
		if it.unlock.Clicked(gtx) {
			submit = true
		}
		if changed {
			it.pwErr = ""
		}
		if (submit || changed) && !it.checking {
			p.submitPassword(it, submit)
		}
	}
	it := p.selected()
	if it != nil && it.an != nil {
		p.mode.Value = string(it.mode)
		if p.mode.Update(gtx) {
			it.mode = planMode(p.mode.Value)
			if k, ok := modeKeep(it.mode, it.an); ok {
				it.setKeep(k)
			}
		}
		changed := false
		for i := range it.checks {
			if it.checks[i].Update(gtx) {
				changed = true
			}
		}
		if changed {
			it.mode = matchMode(it.keep(), it.an, it.mode)
			// the segmented control is drawn in this frame too
			p.mode.Value = string(it.mode)
		}
		if p.applyAll.Clicked(gtx) {
			for _, o := range p.items {
				if o == it || o.an == nil {
					continue
				}
				if k, ok := modeKeep(it.mode, o.an); ok {
					o.setKeep(k)
					o.mode = it.mode
				} else if len(o.checks) == len(it.checks) {
					o.setKeep(it.keep())
					o.mode = matchMode(o.keep(), o.an, modeCustom)
				}
			}
		}
	}
	if p.extract.Clicked(gtx) && p.canExtract() && p.onExtract != nil {
		items := p.items
		opt := batchOptions{DeleteOriginal: p.del.Value}
		if p.anyContinues() { // the checkbox is shown: it decides
			cont := p.cont.Value
			opt.Continue = &cont
		}
		p.items, p.cur, p.added = nil, 0, nil
		slog.Info("extract clicked in the preview", "items", len(items), "dest", p.dest,
			"deleteOriginal", opt.DeleteOriginal, "continuous", opt.Continue != nil && *opt.Continue)
		p.onExtract(items, p.dest, opt)
	}
}

// canExtract reports whether the batch can start: there are archives and
// every encrypted one has a (checked, where possible) password.
func (p *planner) canExtract() bool {
	return len(p.items) > 0 && !slices.ContainsFunc(p.items, (*planItem).needsPassword)
}

// extractHint explains why the extract button is disabled, or is "".
func (p *planner) extractHint() string {
	missing, checking := 0, 0
	for _, it := range p.items {
		if it.needsPassword() {
			missing++
			if it.checking || it.loading {
				checking++
			}
		}
	}
	switch {
	case missing == 0:
		return ""
	case missing == checking:
		return T("Checking the password…")
	}
	return N("Enter the password of {{.Count}} encrypted archive first",
		"Enter the passwords of {{.Count}} encrypted archives first", missing-checking)
}

// pathExists marks result entries that already exist, and sampleDir shows
// some of what the destination already holds (both replaced for screenshots).
var (
	pathExists = fsutil.Exists
	sampleDir  = readSample
)

// maxOnDisk caps the existing entries shown per destination folder.
const maxOnDisk = 10

// result builds (and caches) the tree of what the destination will contain:
// the planned folders and the payload, with what the destination folder
// already holds listed after them (dimmed, not expandable) so the result can
// be judged in context.
func (p *planner) result(it *planItem) *engine.Node {
	keep := it.keep()
	target := p.target(it)
	comps := keep.Components(it.name, it.an.Chain)
	key := target + "\x00" + strings.Join(comps, "\x00")
	if key == it.resKey && it.resRoot != nil {
		return it.resRoot
	}
	it.resKey = key
	it.resBadges = map[*engine.Node]badgeKind{}
	root := &engine.Node{Name: target, Dir: true}
	it.res.expand(root)
	parent, path := root, target
	for _, c := range comps {
		n := &engine.Node{Name: c, Dir: true}
		path = filepath.Join(path, c)
		it.resBadges[n] = badgeNew
		if pathExists(path) {
			it.resBadges[n] = badgeExists
		}
		parent.Children = []*engine.Node{n}
		it.res.expand(n)
		parent = n
	}
	payload := engine.Payload(*it.an)
	parent.Children = payload.Children
	parent.Truncated = payload.Truncated
	// the payload lands in the destination or an existing folder: mark clashes
	if parent == root || it.resBadges[parent] == badgeExists {
		for _, c := range payload.Children {
			if pathExists(filepath.Join(path, c.Name)) {
				it.resBadges[c] = badgeExists
			}
		}
	}
	addExisting(it, root, target)
	it.resRoot = root
	return root
}

// addExisting appends to the destination node root a glimpse of what the
// folder dir already holds under names not planned: the item's own archive
// volumes (badgeSource), then up to maxOnDisk other entries (badgeOnDisk)
// and a "…" row when there are more. Existing folders are shown without
// their content.
func addExisting(it *planItem, root *engine.Node, dir string) {
	taken := func(name string) bool {
		return slices.ContainsFunc(root.Children, func(c *engine.Node) bool { return strings.EqualFold(c.Name, name) })
	}
	var add []*engine.Node
	var volumes []string // base names of the volumes found in dir
	for _, v := range it.set.Volumes {
		name := filepath.Base(v)
		if strings.EqualFold(filepath.Dir(v), filepath.Clean(dir)) && !taken(name) && pathExists(v) {
			volumes = append(volumes, name)
			c := &engine.Node{Name: name}
			it.resBadges[c] = badgeSource
			add = append(add, c)
		}
	}
	entries, more, err := sampleDir(dir, maxOnDisk, func(name string) bool {
		return !taken(name) && !slices.ContainsFunc(volumes, func(v string) bool { return strings.EqualFold(v, name) })
	})
	if err != nil {
		slog.Debug("cannot list the destination", "dir", dir, "err", err)
	}
	// by name only, like the listing itself (NTFS keeps names in order): a
	// folders-first order would hide that unread folders may follow the "…"
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})
	for _, e := range entries {
		c := &engine.Node{Name: e.Name(), Dir: e.IsDir()}
		it.resBadges[c] = badgeOnDisk
		add = append(add, c)
	}
	if more {
		c := &engine.Node{Name: "…"}
		it.resBadges[c] = badgeMore
		add = append(add, c)
	}
	root.Children = slices.Concat(root.Children, add)
}

// readSample reads the entries of dir in the directory's own order and
// returns the first n that keep accepts, and whether there are more; it
// stops one entry past them.
func readSample(dir string, n int, keep func(name string) bool) (out []os.DirEntry, more bool, err error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	for {
		batch, err := f.ReadDir(n + 1 - len(out))
		for _, e := range batch {
			if !keep(e.Name()) {
				continue
			}
			if len(out) == n {
				return out, true, nil
			}
			out = append(out, e)
		}
		if err != nil { // io.EOF at the end; on a read error, show what was read
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return out, false, err
		}
	}
}

// ---- layout ---------------------------------------------------------------

// Layout draws the planner. Callers run update first: it may empty the
// planner (extract, clear, last archive removed), and then the page shown
// instead must be drawn in the same frame.
func (p *planner) Layout(gtx C, th *Theme) D {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return p.fileList(gtx, th) }),
		vgap(12),
		layout.Flexed(1, func(gtx C) D { return p.detail(gtx, th) }),
		vgap(12),
		layout.Rigid(func(gtx C) D { return p.footer(gtx, th) }),
	)
}

func (p *planner) fileList(gtx C, th *Theme) D {
	return Card(gtx, func(gtx C) D {
		return col(gtx,
			layout.Rigid(func(gtx C) D {
				return row(gtx,
					layout.Flexed(1, th.Heading(N("{{.Count}} archive", "{{.Count}} archives", len(p.items))).Layout),
					layout.Rigid(func(gtx C) D {
						if p.compact {
							return D{}
						}
						return row(gtx,
							layout.Rigid(func(gtx C) D { return th.Button(gtx, &p.add, btnGhost, T("Add…")) }),
							layout.Rigid(func(gtx C) D { return th.Button(gtx, &p.clear, btnGhost, T("Clear")) }),
						)
					}),
				)
			}),
			vgap(6),
			layout.Rigid(func(gtx C) D {
				// rows with a password line are taller
				fields := 0
				for _, it := range p.items {
					if it.showField() {
						fields++
					}
				}
				h := min(32*3.5+pwLineHeight*float32(min(fields, 3)), 32*3.5+pwLineHeight*2.5)
				gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(h)))
				return th.list(gtx, &p.files, len(p.items), func(gtx C, i int) D { return p.fileRow(gtx, th, i) })
			}),
		)
	})
}

// pwLineHeight is about the height of the password lines under a file name
// (dp): the field and a message.
const pwLineHeight = 58

func (p *planner) itemStatus(it *planItem) (string, color.NRGBA) {
	switch {
	case it.loading:
		return T("Reading…"), colFaint
	case it.locked: // shown by the lock icon
		return "", colFaint
	case it.err != "":
		return T("Cannot preview"), colWarn
	case it.an != nil:
		return T(it.an.Shape.String()), colFaint
	}
	return "", colFaint
}

// lockState tells whether an item is encrypted, and if so whether its
// password is known and checked (found in the password book, or typed and
// checked), or being looked for.
func (it *planItem) lockState() (encrypted, unlocked, busy bool) {
	if !it.encrypted() && !(it.loading && it.typed) {
		return false, false, false
	}
	busy = it.checking || it.loading
	unlocked = !busy && !it.locked && it.password != "" && !it.unverified
	// the password book button spins while the book is tried
	return true, unlocked, busy && !it.tryingBook
}

// passwordMessage is the state of the password shown under the field.
func (it *planItem) passwordMessage() (string, color.NRGBA) {
	switch {
	case it.tryingBook: // the password book button spins
		return "", colFaint
	case it.checking:
		return T("Checking the password…"), colFaint
	case it.pwErr != "":
		return it.pwErr, colDanger
	case it.locked:
		return T("Enter the password to see the content"), colFaint
	case it.checkErr:
		return T("The password could not be checked; it is checked when extracting"), colWarn
	case !it.listing.Testable():
		return T("Checked when extracting"), colFaint
	}
	return "", colFaint
}

// passwordLine is the second line of the row of an encrypted archive: the
// password field with its "Unlock" button (or Enter), "save to the password
// book", and the state of the password under the field.
func (p *planner) passwordLine(gtx C, th *Theme, it *planItem) D {
	msg, msgC := it.passwordMessage()
	untestable := !it.locked && !it.listing.Testable() // taken as typed: nothing to unlock
	return layout.Inset{Top: 6, Left: 28}.Layout(gtx, func(gtx C) D {
		return col(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(240))
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						if it.checking {
							gtx = gtx.Disabled()
						}
						return it.in.layoutField(gtx, th, T("Password"))
					}),
					layout.Rigid(func(gtx C) D {
						if untestable {
							return D{}
						}
						if it.checking || it.in.text() == "" {
							gtx = gtx.Disabled()
						}
						return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D {
							return th.Button(gtx, &it.unlock, btnSecondary, T("Unlock"))
						})
					}),
					layout.Rigid(func(gtx C) D {
						if !it.prof.cfg.PasswordBook.InUse() || it.tryingBook {
							// while the book is tried the field is locked too
							return D{}
						}
						return layout.Inset{Left: 12}.Layout(gtx, func(gtx C) D {
							return it.in.layoutSave(gtx, th, T("Add to the password book"))
						})
					}),
				)
			}),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(240))
				return it.in.layoutList(gtx, th, gtx.Dp(120))
			}),
			layout.Rigid(func(gtx C) D {
				if msg == "" {
					return D{}
				}
				return layout.Inset{Top: 3, Left: 2}.Layout(gtx, func(gtx C) D {
					l := th.Text(12, msgC, msg)
					l.MaxLines = 2
					return l.Layout(gtx)
				})
			}),
		)
	})
}

func (p *planner) fileRow(gtx C, th *Theme, i int) D {
	it := p.items[i]
	selected := i == p.cur
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return it.sel.Layout(gtx, func(gtx C) D {
		bg := colSurface
		if selected {
			bg = colAccentSoft
		} else if it.sel.Hovered() {
			bg = colSubtle
		}
		return surface(gtx, bg, bg, 6, layout.Inset{Top: 4, Bottom: 4, Left: 8, Right: 2}, func(gtx C) D {
			if !it.showField() {
				return p.nameLine(gtx, th, it, selected)
			}
			return col(gtx,
				layout.Rigid(func(gtx C) D { return p.nameLine(gtx, th, it, selected) }),
				layout.Rigid(func(gtx C) D { return p.passwordLine(gtx, th, it) }),
			)
		})
	})
}

// nameLine is the first line of a file row: name, lock icon, status, mode.
func (p *planner) nameLine(gtx C, th *Theme, it *planItem, selected bool) D {
	status, statusC := p.itemStatus(it)
	return row(gtx,
		layout.Rigid(func(gtx C) D { return icon(gtx, icArchive, colFaint, 18) }),
		hgap(10),
		layout.Rigid(func(gtx C) D {
			l := th.Body(filepath.Base(it.set.First))
			l.MaxLines = 1
			if selected {
				l.Font.Weight = font.Medium
			}
			return l.Layout(gtx)
		}),
		layout.Rigid(func(gtx C) D {
			encrypted, unlocked, busy := it.lockState()
			if !encrypted {
				return D{}
			}
			return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D {
				if busy { // looking for or checking the password
					return spinner(gtx, th, 15, colWarn)
				}
				ic, c := icLock, colWarn
				if unlocked {
					ic, c = icLockOpen, colSuccess
				}
				return icon(gtx, ic, c, 15)
			})
		}),
		hgap(10),
		layout.Flexed(1, func(gtx C) D {
			l := th.Text(12, statusC, status)
			l.MaxLines = 1
			l.Truncator = "…"
			return l.Layout(gtx)
		}),
		layout.Rigid(func(gtx C) D {
			if it.an == nil {
				return D{}
			}
			return layout.Inset{Right: 6}.Layout(gtx, th.Small(T(modeLabel(it.mode, it.an))).Layout)
		}),
		layout.Rigid(func(gtx C) D { return th.IconButton(gtx, &it.remove, icClose, 16) }),
	)
}

func (p *planner) detail(gtx C, th *Theme) D {
	it := p.selected()
	if it == nil {
		return D{}
	}
	return Card(gtx, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return th.Muted(T("Mode")).Layout(gtx) }),
					hgap(12),
					layout.Rigid(func(gtx C) D {
						if it.an == nil {
							gtx = gtx.Disabled()
						}
						var segs []segment
						for _, m := range planModes(it.an) {
							segs = append(segs, segment{string(m), T(modeLabel(m, it.an))})
						}
						return th.Segmented(gtx, &p.mode, segs)
					}),
					layout.Flexed(1, layout.Spacer{}.Layout),
					layout.Rigid(func(gtx C) D {
						if len(p.items) < 2 || it.an == nil {
							return D{}
						}
						return th.Button(gtx, &p.applyAll, btnGhost, T("Apply to all"))
					}),
				)
			}),
			vgap(12),
			layout.Flexed(1, func(gtx C) D {
				switch {
				case it.loading:
					return layout.Center.Layout(gtx, th.Muted(T("Reading the archive…")).Layout)
				case it.locked:
					return layout.Center.Layout(gtx,
						th.Muted(T("The file names are encrypted too. Enter the password above to see the content.")).Layout)
				case it.err != "":
					return layout.Center.Layout(gtx, func(gtx C) D {
						return col(gtx,
							layout.Rigid(th.Text(13, colDanger, it.err).Layout),
							vgap(6),
							layout.Rigid(th.Small(T("It is extracted with the auto extraction rule.")).Layout),
						)
					})
				case it.an == nil:
					return D{}
				}
				return p.trees(gtx, th, it)
			}),
		)
	})
}

func (p *planner) trees(gtx C, th *Theme, it *planItem) D {
	res := p.result(it)
	pane := func(title, hint string, w layout.Widget) layout.FlexChild {
		return layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return row(gtx,
						layout.Rigid(th.Text(12.5, colMuted, title).Layout),
						hgap(8),
						layout.Flexed(1, func(gtx C) D {
							l := th.Small(hint)
							l.MaxLines = 1
							return l.Layout(gtx)
						}),
					)
				}),
				vgap(6),
				layout.Flexed(1, func(gtx C) D {
					return surface(gtx, colSubtle, colBorder, 6, layout.UniformInset(4), func(gtx C) D {
						gtx.Constraints.Min = gtx.Constraints.Max
						return w(gtx)
					})
				}),
			)
		})
	}
	return layout.Flex{}.Layout(gtx,
		pane(T("Archive content"), T("Uncheck a level to drop it"), func(gtx C) D {
			it.src.checks = true
			return it.src.Layout(gtx, th, it.srcRoot, func(n *engine.Node) rowDeco {
				lvl, isLevel := it.level[n]
				if !isLevel {
					return rowDeco{}
				}
				on := it.checks[lvl].Value
				d := rowDeco{check: &it.checks[lvl], dim: !on, strong: on}
				if lvl == 0 {
					d.icon, d.iconC = icArchive, colAccent
					if on {
						d.badge, d.kind = T("New folder"), badgeNew
					}
				}
				return d
			})
		}),
		hgap(12),
		pane(T("Result"), N("{{.Count}} item", "{{.Count}} items", len(engine.Payload(*it.an).Children)), func(gtx C) D {
			return it.res.Layout(gtx, th, res, func(n *engine.Node) rowDeco {
				if n == res {
					return rowDeco{icon: icOpen, iconC: colFolder, strong: true}
				}
				switch it.resBadges[n] {
				case badgeNew:
					return rowDeco{badge: T("New"), kind: badgeNew, strong: true}
				case badgeExists:
					return rowDeco{badge: T("Exists"), kind: badgeExists}
				case badgeOnDisk: // already in the destination, left as is
					return rowDeco{dim: true, noSize: true}
				case badgeMore: // more of them than shown
					return rowDeco{dim: true, noIcon: true, noSize: true}
				case badgeSource: // this archive, deleted afterwards if asked
					if p.del.Value {
						return rowDeco{icon: icArchive, dim: true, noSize: true, strike: true,
							badge: T("To delete"), kind: badgeDelete}
					}
					return rowDeco{icon: icArchive, dim: true, noSize: true, badge: T("Source"), kind: badgeSource}
				}
				return rowDeco{}
			})
		}),
	)
}

func (p *planner) footer(gtx C, th *Theme) D {
	it := p.selected()
	return col(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Dp(72)
					return th.Muted(T("Extract to")).Layout(gtx)
				}),
				layout.Flexed(1, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return surface(gtx, colSurface, colBorder, 7, layout.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}, func(gtx C) D {
						path, note := p.dest, ""
						if path == "" && it != nil {
							path = p.target(it)
							note = T("next to the archive")
							if len(p.items) > 1 {
								note = T("next to each archive")
							}
						}
						return row(gtx,
							layout.Rigid(func(gtx C) D { return icon(gtx, icFolder, colFolder, 16) }),
							hgap(8),
							layout.Rigid(func(gtx C) D {
								l := th.Text(13.5, colText, path)
								l.MaxLines = 1
								return l.Layout(gtx)
							}),
							layout.Flexed(1, func(gtx C) D {
								if note == "" {
									return D{}
								}
								l := th.Text(12.5, colFaint, "  ·  "+note)
								l.MaxLines = 1
								return l.Layout(gtx)
							}),
						)
					})
				}),
				hgap(8),
				layout.Rigid(func(gtx C) D { return th.Button(gtx, &p.chooseDest, btnSecondary, T("Choose…")) }),
				layout.Rigid(func(gtx C) D {
					if p.dest == "" {
						return D{}
					}
					return layout.Inset{Left: 4}.Layout(gtx, func(gtx C) D { return th.Button(gtx, &p.resetDest, btnGhost, T("Reset")) })
				}),
			)
		}),
		vgap(12),
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return th.Checkbox(gtx, &p.del, T("Delete the original archive afterwards (to the Recycle Bin)"))
				}),
				layout.Rigid(func(gtx C) D {
					if !p.anyContinues() {
						return D{}
					}
					return layout.Inset{Left: 16}.Layout(gtx, func(gtx C) D {
						return th.Checkbox(gtx, &p.cont, T("Then extract the inner archive too"))
					})
				}),
				layout.Flexed(1, layout.Spacer{}.Layout),
				layout.Rigid(func(gtx C) D {
					if !p.canExtract() || !p.st.sevenZipOK() {
						gtx = gtx.Disabled()
					}
					label := T("Extract")
					if len(p.items) > 1 {
						label = N("Extract {{.Count}} archive", "Extract {{.Count}} archives", len(p.items))
					}
					return th.Button(gtx, &p.extract, btnPrimary, label)
				}),
			)
		}),
		layout.Rigid(func(gtx C) D {
			// why the button is disabled, right under it
			hint := p.extractHint()
			if hint == "" {
				return D{}
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
				return layout.E.Layout(gtx, th.Text(12, colWarn, hint).Layout)
			})
		}),
	)
}

// jobsFor converts planner items into engine plans.
func jobsFor(items []*planItem, opt batchOptions) ([]archive.Set, []engine.Plan) {
	sets := make([]archive.Set, len(items))
	plans := make([]engine.Plan, len(items))
	for i, it := range items {
		if it.cancel != nil {
			it.cancel()
		}
		del, cont := opt.DeleteOriginal, it.prof.cont
		if opt.Continue != nil {
			cont = *opt.Continue
		}
		sets[i] = it.set
		// the engine saves only while the password book is in use
		plans[i] = engine.Plan{DeleteOriginal: &del, Continue: &cont, Password: it.password,
			SavePassword: it.typed && it.in.save.Value}
		if it.an != nil {
			k := it.keep()
			plans[i].Keep, plans[i].ChainLen = &k, len(it.an.Chain)
		}
	}
	return sets, plans
}
