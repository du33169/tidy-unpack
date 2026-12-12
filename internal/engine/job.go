// Package engine implements the smart extraction flow:
//
//  1. 7z extracts the archive into a hidden staging dir next to it
//     (same volume, so later moves are cheap renames);
//  2. the content is classified (single file / single dir / nested / multiple);
//  3. the configured action (or the user's choice) decides which wrapper
//     levels are kept;
//  4. results are moved into place, resolving name conflicts; replacing or
//     removing a volume of the archive itself is always asked (placer);
//  5. optionally the original archive (all volumes) goes to the recycle bin,
//     each volume only if it is still the file seen before extraction.
//
// Continuous extraction is not part of a run: when the result is a single
// archive placed directly in the destination, Result.Next names it and the
// caller starts a new, complete run on it under the global rule.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/fsutil"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
	"tidyunpack/internal/winx"
)

// ErrCanceled is returned when the user cancels a prompt.
var ErrCanceled = errors.New("canceled")

// recycle moves paths to the recycle bin; tests replace it.
var recycle = winx.Recycle

// LayoutRequest is shown to the user when the action is "ask".
type LayoutRequest struct {
	ArchivePath    string
	ArchiveName    string
	DestDir        string
	Analysis       Analysis
	Initial        Keep
	DeleteOriginal bool
}

// PasswordRequest is shown to the user when an archive needs a password.
type PasswordRequest struct {
	ArchiveName  string
	Retry        bool     // the last password was wrong
	MaybeDamaged bool     // the last extraction failed in a way damaged data causes too (sevenzip.ErrPasswordOrData)
	Choices      []string // saved passwords to pick from
	BookTried    bool     // the password book (Choices) was tried and none of it works
	CanSave      bool     // offer "save to the password book" (it is used: PasswordBookSettings.InUse)
	Save         bool     // initial state of "save to the password book"
}

// Prompter asks the user. All methods are called from the worker goroutine
// and block until answered. ok=false means cancel.
type Prompter interface {
	ChooseLayout(req LayoutRequest) (keep Keep, deleteOriginal bool, ok bool)
	// Password asks for a password; save reports whether the user wants it
	// added to the password book once it works.
	Password(req PasswordRequest) (password string, save bool, ok bool)
	Conflict(req ConflictRequest) (choice config.Conflict, applyToAll bool, ok bool)
}

// ConflictRequest is shown to the user when a destination already exists.
type ConflictRequest struct {
	Target   string // the existing item
	RenameTo string // where the new item goes when the answer is rename
	// Source, when set, is the volume of the archive being extracted that is
	// Target or lies inside it: the answer decides about the archive itself.
	// It is asked even after an "apply to all" answer, which it does not
	// set; only rename, replace and skip apply.
	Source string
}

// Reporter receives progress. pct < 0 means indeterminate.
type Reporter func(stage string, pct int)

// Options for one batch.
type Options struct {
	Config   *config.Config
	Rule     config.Rule // usually Config.Rule.Global, overridden by --mode
	DestDir  string      // where results go; "" = next to each archive
	Prompter Prompter
	// SavePassword (may be nil) is called on the worker goroutine with a
	// password the user typed and asked to keep, once it has worked.
	SavePassword func(password string)
}

// Result of one archive.
type Result struct {
	Outputs []string
	Deleted bool
	// Next is the archive to extract next with a new run (continuous
	// extraction, Config.Behavior.ExtractNestedArchives), or "".
	Next string
}

// Runner runs jobs sequentially; it remembers "apply to all" conflict answers.
type Runner struct {
	opt    Options
	sticky config.Conflict
}

func NewRunner(opt Options) *Runner { return &Runner{opt: opt} }

// Plan holds choices made before extraction (in the preview UI).
type Plan struct {
	Keep           *Keep // layout chosen for the analysis the preview saw
	ChainLen       int   // len(Analysis.Chain) of that analysis
	DeleteOriginal *bool
	Continue       *bool // continuous extraction for this run (else Config.Behavior.ExtractNestedArchives)
	Password       string
	SavePassword   bool // add Password to the password book once extraction succeeds
}

// Run extracts one archive set using the configured rule.
func (r *Runner) Run(ctx context.Context, set archive.Set, report Reporter) (Result, error) {
	return r.RunPlan(ctx, set, Plan{}, report)
}

// RunPlan extracts one archive set; plan overrides the configured layout.
func (r *Runner) RunPlan(ctx context.Context, set archive.Set, plan Plan, report Reporter) (res Result, err error) {
	cfg := r.opt.Config
	if report == nil {
		report = func(string, int) {}
	}
	dest := r.opt.DestDir
	if dest == "" {
		dest = filepath.Dir(set.First)
	}
	name := archive.BaseName(set.First)
	// identities of the volumes, so that only these very files are deleted
	ids := make([]os.FileInfo, len(set.Volumes))
	for i, v := range set.Volumes {
		ids[i], _ = fileID(v) // nil: unknown, never deleted
	}

	log := slog.With("archive", set.First)
	log.Info("run started", "volumes", len(set.Volumes), "dest", dest, "rule", r.opt.Rule,
		"planned", plan.Keep != nil, "withPassword", plan.Password != "")

	staging, err := os.MkdirTemp(dest, "."+appinfo.ID+"-")
	if err != nil {
		log.Error("cannot create the staging folder", "dest", dest, "err", err)
		return res, fmt.Errorf("%s: %w", i18n.T("Cannot create a temporary folder in {{.Dir}}", "Dir", dest), err)
	}
	log.Debug("staging folder created", "path", staging)
	winx.SetHidden(staging)
	defer func() {
		if err := os.RemoveAll(staging); err != nil {
			log.Warn("cannot remove the staging folder", "path", staging, "err", err)
		}
	}()

	extractDir := filepath.Join(staging, "x")
	outDir := filepath.Join(staging, "o")

	// 1. extract, finding a password when needed
	if err := r.extract(ctx, set.First, extractDir, plan.Password, plan.SavePassword, name, report); err != nil {
		return res, err
	}

	// 2. classify
	report(i18n.T("Organizing"), -1)
	root := extractDir
	an, err := Analyze(root)
	if err != nil {
		log.Warn("cannot classify the extracted content", "err", err)
		return res, err
	}
	log.Info("content classified", "shape", an.Shape.String(), "chain", an.Chain)

	// 3. decide
	act := cfg.Resolve(r.opt.Rule, an.Shape)
	deleteOrig := cfg.Behavior.DeleteArchiveAfterExtract
	if plan.DeleteOriginal != nil {
		deleteOrig = *plan.DeleteOriginal
	}
	var keep Keep
	if plan.Keep != nil && plan.ChainLen == len(an.Chain) {
		keep = *plan.Keep
		log.Debug("layout from the preview", "keep", keep)
	} else if act == config.ActAsk {
		if plan.Keep != nil {
			log.Info("the preview's layout no longer fits the content, asking", "previewChain", plan.ChainLen, "chain", len(an.Chain))
		}
		req := LayoutRequest{
			ArchivePath:    set.First,
			ArchiveName:    name,
			DestDir:        dest,
			Analysis:       an,
			Initial:        KeepFor(config.DefaultAction(an.Shape), len(an.Chain)),
			DeleteOriginal: deleteOrig,
		}
		var ok bool
		keep, deleteOrig, ok = r.opt.Prompter.ChooseLayout(req)
		if !ok {
			log.Info("layout choice canceled by the user")
			return res, ErrCanceled
		}
		log.Info("layout chosen by the user", "keep", keep, "deleteOriginal", deleteOrig)
	} else {
		keep = KeepFor(act, len(an.Chain))
		log.Info("layout from the rule", "action", act, "keep", keep)
	}

	// 4. build the final shape inside staging, then move into place
	payload := filepath.Join(append([]string{root}, an.Chain...)...)
	target := filepath.Join(append([]string{outDir}, keep.Components(name, an.Chain)...)...)
	if err := os.MkdirAll(target, 0o755); err != nil {
		log.Error("cannot create the layout folder", "path", target, "err", err)
		return res, err
	}
	entries, err := os.ReadDir(payload)
	if err != nil {
		log.Error("cannot read the extracted content", "path", payload, "err", err)
		return res, err
	}
	for _, e := range entries {
		if err := os.Rename(filepath.Join(payload, e.Name()), filepath.Join(target, e.Name())); err != nil {
			log.Error("cannot move an extracted item into the layout", "item", e.Name(), "err", err)
			return res, err
		}
	}
	if err := removeChain(root, an.Chain); err != nil {
		log.Error("cannot remove the dropped wrapper folders", "err", err)
		return res, err
	}
	tops, err := os.ReadDir(outDir)
	if err != nil {
		log.Error("cannot read the layout folder", "path", outDir, "err", err)
		return res, err
	}
	pl := &placer{r: r, volumes: set.Volumes}
	for _, e := range tops {
		out, err := pl.place(filepath.Join(outDir, e.Name()), filepath.Join(dest, e.Name()))
		res.Deleted = res.Deleted || len(pl.recycled) > 0
		if err != nil {
			if !errors.Is(err, ErrCanceled) {
				log.Error("cannot place an item", "item", e.Name(), "dest", dest, "err", err)
			}
			return res, err
		}
		if out != "" {
			log.Debug("item placed", "path", out)
			res.Outputs = append(res.Outputs, out)
		} else {
			log.Debug("item not placed: the existing one is kept", "item", e.Name())
		}
	}
	log.Info("content placed", "outputs", res.Outputs)

	// canceled while placing (placing itself is not interrupted: stopping
	// halfway would leave a partly old, partly new destination): keep what
	// was placed, but never delete the original after a cancel
	if err := ctx.Err(); err != nil {
		log.Info("run canceled after placing; the original archive is kept")
		return res, err
	}

	// 5. delete the original archive, unless the user kept it over new content
	if deleteOrig && !pl.kept {
		report(i18n.T("Deleting the original archive"), -1)
		var del, changed []string
		for i, v := range set.Volumes {
			if slices.Contains(pl.recycled, v) {
				continue
			}
			switch err := unchanged(v, ids[i]); {
			case errors.Is(err, os.ErrNotExist):
			case err != nil:
				changed = append(changed, filepath.Base(v))
			default:
				del = append(del, v)
			}
		}
		if err := recycle(del...); err != nil {
			log.Error("cannot recycle the original archive", "volumes", del, "err", err)
			return res, fmt.Errorf("%s: %w", i18n.T("Extracted, but deleting the original failed"), err)
		}
		if len(del) > 0 {
			log.Info("original archive recycled", "volumes", del)
		}
		res.Deleted = res.Deleted || len(del) > 0
		if len(changed) > 0 {
			log.Warn("original archive changed during extraction, not deleted", "volumes", changed)
			return res, errors.New(i18n.T("Extracted, but the original archive was changed meanwhile and was not deleted: {{.Files}}",
				"Files", strings.Join(changed, ", ")))
		}
	} else if deleteOrig {
		log.Info("original archive kept: the user kept a volume over new content")
	}
	cont := cfg.Behavior.ExtractNestedArchives
	if plan.Continue != nil {
		cont = *plan.Continue
	}
	res.Next = nextArchive(res.Outputs, dest, cont)
	if res.Next != "" {
		log.Info("continuous extraction: next archive", "next", res.Next)
	}
	log.Info("run finished", "outputs", len(res.Outputs), "deleted", res.Deleted)
	report(i18n.T("Done"), 100)
	return res, nil
}

// removeChain removes the emptied wrapper folders of chain below root,
// innermost first, and fails when anything else is left in root: that content
// was not moved, and removing the staging folder would lose it.
func removeChain(root string, chain []string) error {
	left := errors.New(i18n.T("Part of the extracted content could not be organized"))
	for i := len(chain); i > 0; i-- {
		if err := os.Remove(filepath.Join(append([]string{root}, chain[:i]...)...)); err != nil {
			return fmt.Errorf("%w: %w", left, err)
		}
	}
	es, err := readUpTo(root, 1)
	if err != nil {
		return err
	}
	if len(es) > 0 {
		return fmt.Errorf("%w: %s", left, es[0].Name())
	}
	return nil
}

// nextArchive returns the archive to extract next (see Result.Next): the
// only output when it is a file in the continuous extraction list
// (archive.IsNested) placed directly in dest, else "".
func nextArchive(outputs []string, dest string, auto bool) string {
	if !auto || len(outputs) != 1 {
		return ""
	}
	p := outputs[0]
	if !strings.EqualFold(filepath.Dir(p), filepath.Clean(dest)) || !archive.IsNested(p) {
		return ""
	}
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return ""
	}
	return p
}

// extract runs 7z on archivePath into a fresh outDir. Without a password the
// archive is listed first, so that an encrypted one is not extracted in vain.
// When a password is needed the password book is tried first, if that is quick
// (sevenzip.Listing.Testable), then the user is asked (naming the archive
// displayName) until it works or the user cancels. A password the user asked
// to save (savePassword for the given one) is saved once extraction succeeds.
func (r *Runner) extract(ctx context.Context, archivePath, outDir, password string, savePassword bool, displayName string, report Reporter) error {
	stage := i18n.T("Extracting")
	exe := r.opt.Config.Integration.SevenZipPath
	book := r.opt.Config.PasswordBook

	var listing sevenzip.Listing
	probed := false
	probe := func() {
		if probed {
			return
		}
		probed = true
		// on errors nothing is known: extraction reports what is wrong
		if l, err := sevenzip.Probe(ctx, exe, archivePath); err == nil {
			listing = l
		}
	}

	var choices []string // offered to the user
	if book.InUse() {
		choices = book.Passwords
	}
	bookTried, bookFailed, asked := false, false, false
	maybeDamaged := false                // the last extraction failed with sevenzip.ErrPasswordOrData
	save := savePassword && book.InUse() // the last answer to "save to the password book"
	toSave := ""                         // the password being tried, when the user asked to save it
	if save {
		toSave = password
	}
	findPassword := func() (string, error) {
		toSave = ""
		if !bookTried && book.AutoTry() && len(book.Passwords) > 0 {
			bookTried = true
			probe()
			if listing.Testable() {
				report(i18n.T("Trying the password book"), -1)
				if pw, err := FindPassword(ctx, exe, archivePath, listing, book); err == nil {
					return pw, nil
				}
				bookFailed = true // still offered: the dialog says they were tried
			} else {
				slog.Debug("password book not tried: passwords cannot be tested quickly", "archive", archivePath)
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		report(i18n.T("Waiting for the password"), -1)
		slog.Info("asking for the password", "archive", archivePath, "retry", asked, "maybeDamaged", maybeDamaged, "bookTried", bookFailed)
		pw, sv, ok := r.opt.Prompter.Password(PasswordRequest{ArchiveName: displayName, Retry: asked,
			MaybeDamaged: maybeDamaged, Choices: choices, BookTried: bookFailed, CanSave: book.InUse(), Save: save})
		if !ok {
			slog.Info("password prompt canceled by the user", "archive", archivePath)
			return "", ErrCanceled
		}
		slog.Debug("password entered", "archive", archivePath, "save", sv)
		asked, save = true, sv && book.InUse()
		if save {
			toSave = pw
		}
		return pw, nil
	}

	needed := false
	if password == "" {
		probe()
		needed = listing.NeedsPassword()
		if needed {
			slog.Info("archive is encrypted", "archive", archivePath, "headersEncrypted", listing.HeadersEncrypted)
		}
	}
	for {
		if needed {
			pw, err := findPassword()
			if err != nil {
				return err
			}
			password = pw
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		os.RemoveAll(outDir)
		if err := os.Mkdir(outDir, 0o755); err != nil {
			return err
		}
		report(stage, 0)
		err := sevenzip.Extract(ctx, exe, archivePath, outDir, password,
			func(p int) { report(stage, p) })
		if err == nil && toSave != "" {
			slog.Info("saving the password that worked to the password book", "archive", archivePath)
			r.savePassword(toSave)
		}
		if !errors.Is(err, sevenzip.ErrPassword) {
			return err
		}
		slog.Info("extraction needs another password", "archive", archivePath, "maybeDamaged", errors.Is(err, sevenzip.ErrPasswordOrData))
		needed = true
		maybeDamaged = errors.Is(err, sevenzip.ErrPasswordOrData)
	}
}

// savePassword adds a password that worked to the password book: to this
// batch's copy for the following archives, and through Options.SavePassword
// to the settings.
func (r *Runner) savePassword(pw string) {
	b := &r.opt.Config.PasswordBook
	if !slices.Contains(b.Passwords, pw) {
		b.Passwords = append(b.Passwords, pw)
	}
	if r.opt.SavePassword != nil {
		r.opt.SavePassword(pw)
	}
}

// placer moves the results of one run into place. It protects the volumes
// of the archive being extracted: nothing replaces or removes one of them
// (or a folder holding one) without asking the user.
type placer struct {
	r        *Runner
	volumes  []string // the archive being extracted
	recycled []string // volumes the user replaced with new content
	kept     bool     // the user kept a volume over new content: keep the archive
}

// place moves src to dst, resolving conflicts. It returns the final path, or
// "" when nothing was placed because the existing item was kept.
func (p *placer) place(src, dst string) (string, error) {
	if !fsutil.Exists(dst) {
		return dst, os.Rename(src, dst)
	}
	if v := p.source(dst, false); v != "" {
		return p.askSource(src, dst, v)
	}
	// always asked, unless the user chose "apply to all" earlier in the batch
	mode := p.r.sticky
	renameTo := ""
	if mode == "" {
		renameTo = uniqueName(dst)
		slog.Info("destination exists, asking", "target", dst)
		choice, all, ok := p.r.opt.Prompter.Conflict(ConflictRequest{Target: dst, RenameTo: renameTo})
		if !ok {
			slog.Info("conflict prompt canceled by the user", "target", dst)
			return "", ErrCanceled
		}
		slog.Info("conflict answered", "target", dst, "choice", choice, "applyToAll", all)
		if all {
			p.r.sticky = choice
		}
		mode = choice
	} else {
		slog.Info("destination exists, using the earlier answer", "target", dst, "choice", mode)
	}
	switch mode {
	case config.ConflictOverwrite, config.ConflictSkip:
		moved, err := p.merge(src, dst, mode == config.ConflictOverwrite)
		if err != nil || !moved {
			return "", err
		}
		return dst, nil
	case config.ConflictReplace:
		if v := p.source(dst, true); v != "" {
			return p.askSource(src, dst, v)
		}
		return dst, p.replace(src, dst)
	default: // rename
		return renameNew(src, dst, renameTo)
	}
}

// renameNew moves src next to the existing dst under a free name: shown,
// the name the user was shown, while it is still free.
func renameNew(src, dst, shown string) (string, error) {
	u := shown
	if u == "" || fsutil.Exists(u) {
		u = uniqueName(dst)
	}
	return u, os.Rename(src, u)
}

// merge moves src into dst. Directories are merged recursively; for files
// overwrite decides whether the existing one is replaced or kept. It reports
// whether anything of src was moved.
func (p *placer) merge(src, dst string, overwrite bool) (bool, error) {
	si, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	di, err := os.Stat(dst)
	if errors.Is(err, os.ErrNotExist) {
		return true, os.Rename(src, dst)
	}
	if err != nil {
		return false, err
	}
	if si.IsDir() && di.IsDir() {
		entries, err := os.ReadDir(src)
		if err != nil {
			return false, err
		}
		moved := false
		for _, e := range entries {
			m, err := p.merge(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), overwrite)
			moved = moved || m
			if err != nil {
				return moved, err
			}
		}
		return moved, nil
	}
	// a volume itself is asked about even when skipping: keeping it and
	// deleting the original afterwards would lose both
	v := p.source(dst, false)
	if v == "" && overwrite {
		v = p.source(dst, true)
	}
	if v != "" {
		out, err := p.askSource(src, dst, v)
		return out != "", err
	}
	if !overwrite {
		return false, nil // keep the existing one; src is discarded with staging
	}
	if err := os.RemoveAll(dst); err != nil {
		return false, err
	}
	return true, os.Rename(src, dst)
}

// askSource resolves a conflict where dst is, or holds, volume v of the
// archive being extracted: the user decides, even after "apply to all".
func (p *placer) askSource(src, dst, v string) (string, error) {
	renameTo := uniqueName(dst)
	slog.Info("destination is or holds the archive itself, asking", "target", dst, "volume", v)
	choice, _, ok := p.r.opt.Prompter.Conflict(ConflictRequest{Target: dst, RenameTo: renameTo, Source: v})
	if !ok {
		slog.Info("conflict prompt canceled by the user", "target", dst)
		return "", ErrCanceled
	}
	slog.Info("conflict about the archive answered", "target", dst, "choice", choice)
	switch choice {
	case config.ConflictReplace:
		return dst, p.replace(src, dst)
	case config.ConflictSkip:
		if p.source(dst, false) != "" {
			p.kept = true
		}
		return "", nil
	default: // rename; overwrite and merging are not offered
		return renameNew(src, dst, renameTo)
	}
}

// replace moves dst to the recycle bin, then src to dst.
func (p *placer) replace(src, dst string) error {
	gone := []string{}
	for _, v := range p.volumes {
		if within(v, dst) {
			gone = append(gone, v)
		}
	}
	if err := recycle(dst); err != nil {
		slog.Error("cannot recycle the existing item", "path", dst, "err", err)
		return fmt.Errorf("%s: %w", i18n.T("Cannot delete the old {{.Path}}", "Path", dst), err)
	}
	slog.Info("existing item recycled to be replaced", "path", dst, "archiveVolumes", gone)
	p.recycled = append(p.recycled, gone...)
	return os.Rename(src, dst)
}

// source returns the first volume that is dst or, with inside, also one
// that lies inside the folder dst; "" if none.
func (p *placer) source(dst string, inside bool) string {
	for _, v := range p.volumes {
		if inside && within(v, dst) || !inside && samePath(v, dst) {
			return v
		}
	}
	return ""
}

// samePath reports whether a and b name the same file: the same path
// (ignoring case, as Windows does) or the same existing file.
func samePath(a, b string) bool {
	if strings.EqualFold(absPath(a), absPath(b)) {
		return true
	}
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

// within reports whether p is dir or lies inside it (ignoring case).
func within(p, dir string) bool {
	if samePath(p, dir) {
		return true
	}
	p, dir = absPath(p), absPath(dir)
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return len(p) > len(dir) && strings.EqualFold(p[:len(dir)], dir)
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return filepath.Clean(p)
}

// fileID returns the file information of p for os.SameFile. It is read
// through an open handle: on Windows, os.Stat may defer reading the file ID
// until os.SameFile, which would then see whatever file is at p by then.
func fileID(p string) (os.FileInfo, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

var errChanged = errors.New("changed")

// unchanged checks that the file at p is still was (fileID): the same file
// with the same size and modification time.
func unchanged(p string, was os.FileInfo) error {
	now, err := fileID(p)
	if err != nil {
		return err
	}
	if was == nil || !os.SameFile(was, now) || now.Size() != was.Size() || !now.ModTime().Equal(was.ModTime()) {
		return errChanged
	}
	return nil
}

func uniqueName(p string) string {
	dir, base := filepath.Split(p)
	stem, ext := base, ""
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		ext = filepath.Ext(base)
		stem = strings.TrimSuffix(base, ext)
	}
	for i := 1; ; i++ {
		c := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if !fsutil.Exists(c) {
			return c
		}
	}
}
