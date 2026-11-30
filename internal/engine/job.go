// Package engine implements the smart extraction flow:
//
//  1. 7z extracts the archive into a hidden staging dir next to it
//     (same volume, so later moves are cheap renames);
//  2. the content is classified (single file / single dir / nested / multiple);
//  3. the configured action (or the user's choice) decides which wrapper
//     levels are kept;
//  4. results are moved into place, resolving name conflicts;
//  5. optionally the original archive (all volumes) goes to the recycle bin.
//
// Continuous extraction is not part of a run: when the result is a single
// archive placed directly in the destination, Result.Next names it and the
// caller starts a new, complete run on it under the global rule.
package engine

import (
	"context"
	"errors"
	"fmt"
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
	ArchiveName string
	Retry       bool     // the last password was wrong
	Choices     []string // saved passwords to pick from
	BookTried   bool     // the password book (Choices) was tried and none of it works
	CanSave     bool     // offer "save to the password book" (it is used: PasswordBookSettings.InUse)
	Save        bool     // initial state of "save to the password book"
}

// Prompter asks the user. All methods are called from the worker goroutine
// and block until answered. ok=false means cancel.
type Prompter interface {
	ChooseLayout(req LayoutRequest) (keep Keep, deleteOriginal bool, ok bool)
	// Password asks for a password; save reports whether the user wants it
	// added to the password book once it works.
	Password(req PasswordRequest) (password string, save bool, ok bool)
	Conflict(target string) (choice config.Conflict, applyToAll bool, ok bool)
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

	staging, err := os.MkdirTemp(dest, "."+appinfo.ID+"-")
	if err != nil {
		return res, fmt.Errorf("%s: %w", i18n.T("Cannot create a temporary folder in {{.Dir}}", "Dir", dest), err)
	}
	winx.SetHidden(staging)
	defer os.RemoveAll(staging)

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
		return res, err
	}

	// 3. decide
	act := cfg.Resolve(r.opt.Rule, an.Shape)
	deleteOrig := cfg.Behavior.DeleteArchiveAfterExtract
	if plan.DeleteOriginal != nil {
		deleteOrig = *plan.DeleteOriginal
	}
	var keep Keep
	if plan.Keep != nil && plan.ChainLen == len(an.Chain) {
		keep = *plan.Keep
	} else if act == config.ActAsk {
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
			return res, ErrCanceled
		}
	} else {
		keep = KeepFor(act, len(an.Chain))
	}

	// 4. build the final shape inside staging, then move into place
	payload := filepath.Join(append([]string{root}, an.Chain...)...)
	target := filepath.Join(append([]string{outDir}, keep.Components(name, an.Chain)...)...)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return res, err
	}
	entries, err := os.ReadDir(payload)
	if err != nil {
		return res, err
	}
	for _, e := range entries {
		if err := os.Rename(filepath.Join(payload, e.Name()), filepath.Join(target, e.Name())); err != nil {
			return res, err
		}
	}
	if err := removeChain(root, an.Chain); err != nil {
		return res, err
	}
	tops, err := os.ReadDir(outDir)
	if err != nil {
		return res, err
	}
	for _, e := range tops {
		out, err := r.place(filepath.Join(outDir, e.Name()), filepath.Join(dest, e.Name()))
		if err != nil {
			return res, err
		}
		if out != "" {
			res.Outputs = append(res.Outputs, out)
		}
	}

	// 5. delete the original archive
	if deleteOrig {
		report(i18n.T("Deleting the original archive"), -1)
		if err := winx.Recycle(set.Volumes...); err != nil {
			return res, fmt.Errorf("%s: %w", i18n.T("Extracted, but deleting the original failed"), err)
		}
		res.Deleted = true
	}
	cont := cfg.Behavior.ExtractNestedArchives
	if plan.Continue != nil {
		cont = *plan.Continue
	}
	res.Next = nextArchive(res.Outputs, dest, cont)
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
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		report(i18n.T("Waiting for the password"), -1)
		pw, sv, ok := r.opt.Prompter.Password(PasswordRequest{ArchiveName: displayName, Retry: asked,
			Choices: choices, BookTried: bookFailed, CanSave: book.InUse(), Save: save})
		if !ok {
			return "", ErrCanceled
		}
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
			r.savePassword(toSave)
		}
		if !errors.Is(err, sevenzip.ErrPassword) {
			return err
		}
		needed = true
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

// place moves src to dst, resolving conflicts. Returns the final path.
func (r *Runner) place(src, dst string) (string, error) {
	if !fsutil.Exists(dst) {
		return dst, os.Rename(src, dst)
	}
	mode := r.opt.Config.Behavior.OnConflict
	if r.sticky != "" {
		mode = r.sticky
	}
	if mode == config.ConflictAsk {
		choice, all, ok := r.opt.Prompter.Conflict(dst)
		if !ok {
			return "", ErrCanceled
		}
		if all {
			r.sticky = choice
		}
		mode = choice
	}
	switch mode {
	case config.ConflictOverwrite:
		return dst, merge(src, dst, true)
	case config.ConflictSkip:
		return dst, merge(src, dst, false)
	case config.ConflictReplace:
		if err := winx.Recycle(dst); err != nil {
			return "", fmt.Errorf("%s: %w", i18n.T("Cannot delete the old {{.Path}}", "Path", dst), err)
		}
		return dst, os.Rename(src, dst)
	default: // rename
		u := uniqueName(dst)
		return u, os.Rename(src, u)
	}
}

// merge moves src into dst. Directories are merged recursively; for files
// overwrite decides whether the existing one is replaced or kept.
func merge(src, dst string, overwrite bool) error {
	si, err := os.Stat(src)
	if err != nil {
		return err
	}
	di, err := os.Stat(dst)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(src, dst)
	}
	if err != nil {
		return err
	}
	if si.IsDir() && di.IsDir() {
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := merge(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), overwrite); err != nil {
				return err
			}
		}
		return nil
	}
	if !overwrite {
		return nil // keep the existing one; src is discarded with staging
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(src, dst)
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
