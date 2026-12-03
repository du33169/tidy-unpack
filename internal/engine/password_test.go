package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"tidyunpack/internal/archive"
	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/sevenzip"
)

// countPrompt answers "secret" and records the retry flags (and the choices)
// it was given.
type countPrompt struct {
	noPrompt
	retries *[]bool
	choices *[]string
}

func (p countPrompt) Password(req PasswordRequest) (string, bool, bool) {
	*p.retries = append(*p.retries, req.Retry)
	if p.choices != nil {
		*p.choices = req.Choices
	}
	return "secret", false, true
}

// encryptedFormats are the ways 7z can encrypt: with and without encrypted
// headers, solid or not, and both zip methods.
var encryptedFormats = []struct {
	name, file string
	args       []string
}{
	{"7z-headers", "enc.7z", []string{"-mhe=on"}},
	{"7z-solid", "enc.7z", nil},
	{"7z-nonsolid", "enc.7z", []string{"-ms=off"}},
	{"zip-zipcrypto", "enc.zip", nil},
	{"zip-aes", "enc.zip", []string{"-mem=AES256"}},
}

func detect7z(t *testing.T) string {
	t.Helper()
	det, _, err := sevenzip.Find(context.Background())
	if err != nil {
		t.Skip("7-Zip not installed")
	}
	return det.Path
}

func encrypt(t *testing.T, exe, dir, file, password string, args ...string) string {
	t.Helper()
	src := t.TempDir()
	// names 7z could take for switches, list files or wildcards; an empty file
	mk(t, src, "A/@x.txt", "A/-y [1].txt", "A/中文/z.txt")
	if err := os.WriteFile(filepath.Join(src, "A", "empty"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	arc := filepath.Join(dir, file)
	if err := run7z(exe, append([]string{"a", "-p" + password, arc, filepath.Join(src, "*")}, args...)...); err != nil {
		t.Fatal(err)
	}
	return arc
}

func TestFindPassword(t *testing.T) {
	exe := detect7z(t)
	ctx := context.Background()
	wrong := make([]string, 9)
	for i := range wrong {
		wrong[i] = fmt.Sprintf("wrong %d", i)
	}
	for _, f := range encryptedFormats {
		t.Run(f.name, func(t *testing.T) {
			password := "secret"
			if f.file == "enc.7z" { // zip passwords depend on the code page
				password = "密 码"
			}
			arc := encrypt(t, exe, t.TempDir(), f.file, password, f.args...)
			listing, err := sevenzip.Probe(ctx, exe, arc)
			if err != nil || !listing.NeedsPassword() || listing.HeadersEncrypted != (f.name == "7z-headers") {
				t.Fatalf("probe: %+v, %v", listing, err)
			}
			for _, n := range []int{1, 4, 64} {
				book := config.PasswordBookSettings{Mode: config.PasswordAuto, MaxConcurrency: n}
				book.Passwords = append(append([]string{}, wrong...), password)
				if got, err := FindPassword(ctx, exe, arc, listing, book); err != nil || got != password {
					t.Errorf("concurrency %d: got %q, %v", n, got, err)
				}
				book.Passwords = wrong
				if got, err := FindPassword(ctx, exe, arc, listing, book); !errors.Is(err, sevenzip.ErrPassword) {
					t.Errorf("concurrency %d, all wrong: got %q, %v", n, got, err)
				}
			}
			book := config.PasswordBookSettings{Passwords: []string{password}, MaxConcurrency: 4}
			if _, err := FindPassword(ctx, exe, arc, listing, book); !errors.Is(err, sevenzip.ErrPassword) {
				t.Errorf("off: %v", err)
			}
		})
	}
}

// When 7z fails for another reason than the password (here the archive is
// gone), that is reported: the password is not known to be wrong.
func TestFindPasswordOtherError(t *testing.T) {
	exe := detect7z(t)
	arc := encrypt(t, exe, t.TempDir(), "enc.7z", "secret")
	listing, err := sevenzip.Probe(context.Background(), exe, arc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(arc); err != nil {
		t.Fatal(err)
	}
	book := config.PasswordBookSettings{Mode: config.PasswordAuto, Passwords: []string{"secret", "other"}, MaxConcurrency: 2}
	if _, err := FindPassword(context.Background(), exe, arc, listing, book); err == nil || errors.Is(err, sevenzip.ErrPassword) {
		t.Errorf("got %v", err)
	}
}

func TestFindPasswordCanceled(t *testing.T) {
	exe := detect7z(t)
	arc := encrypt(t, exe, t.TempDir(), "enc.7z", "secret")
	listing, err := sevenzip.Probe(context.Background(), exe, arc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	book := config.PasswordBookSettings{Mode: config.PasswordAuto, Passwords: []string{"secret"}, MaxConcurrency: 4}
	if _, err := FindPassword(ctx, exe, arc, listing, book); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

// The method names 7z really prints are recognized, and their samples tell
// right from wrong passwords.
func TestFindPasswordMethods(t *testing.T) {
	exe := detect7z(t)
	ctx := context.Background()
	archives := map[string]string{}
	for _, m := range []string{"LZMA", "LZMA2", "PPMd", "BZip2", "Deflate", "Deflate64", "Copy"} {
		archives["7z-"+m] = encrypt(t, exe, t.TempDir(), "enc.7z", "secret", "-m0="+m)
		if m == "LZMA2" { // not a zip method
			continue
		}
		for _, e := range []string{"ZipCrypto", "AES128", "AES192", "AES256"} {
			archives["zip-"+e+"-"+m] = encrypt(t, exe, t.TempDir(), "enc.zip", "secret", "-mm="+m, "-mem="+e)
		}
	}
	for _, f := range []string{"BCJ", "BCJ2", "Delta:4", "ARM64"} {
		archives["7z-"+f] = encrypt(t, exe, t.TempDir(), "enc.7z", "secret", "-m0="+f, "-m1=LZMA2")
	}
	archives["rar5"] = writeRAR5(t, t.TempDir(), "enc.rar", "secret", "a.txt", []byte("hello"), true)
	for name, arc := range archives {
		listing, err := sevenzip.Probe(ctx, exe, arc)
		if err != nil || !listing.Testable() {
			t.Errorf("%s: not testable: %+v, %v", name, listing, err)
			continue
		}
		book := config.PasswordBookSettings{Mode: config.PasswordAuto, Passwords: []string{"wrong", "bad", "secret"}, MaxConcurrency: 4}
		if got, err := FindPassword(ctx, exe, arc, listing, book); err != nil || got != "secret" {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
		book.Passwords = []string{"wrong", "bad"}
		if got, err := FindPassword(ctx, exe, arc, listing, book); !errors.Is(err, sevenzip.ErrPassword) {
			t.Errorf("%s, all wrong: got %q, %v", name, got, err)
		}
	}
}

// Without a quick check the book is not tried, the user is asked at once.
func TestRunNotTestable(t *testing.T) {
	exe := detect7z(t)
	out := t.TempDir()
	arc := writeRAR5(t, out, "enc.rar", "secret", "a.txt", []byte("hello"), false)
	cfg := config.Default()
	cfg.Integration.SevenZipPath = exe
	cfg.PasswordBook.Passwords = []string{"wrong", "secret"}
	var asked []bool
	var choices, stages []string
	r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: countPrompt{retries: &asked, choices: &choices}})
	_, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], func(stage string, _ int) {
		stages = append(stages, stage)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, []bool{false}) || slices.Contains(stages, i18n.T("Trying the password book")) {
		t.Errorf("asked %v, stages %v", asked, stages)
	}
	if !reflect.DeepEqual(choices, cfg.PasswordBook.Passwords) {
		t.Errorf("choices %q", choices)
	}
}

// stagePrompt records the stage shown at each question; its first answer is wrong.
type stagePrompt struct {
	noPrompt
	stage *string
	shown *[]string
}

func (p stagePrompt) Password(PasswordRequest) (string, bool, bool) {
	*p.shown = append(*p.shown, *p.stage)
	if len(*p.shown) == 1 {
		return "nope", false, true
	}
	return "secret", false, true
}

// While the user is asked, the stage says so: not the password book that was
// tried before, nor the extraction that failed.
func TestStageWhileAsking(t *testing.T) {
	exe := detect7z(t)
	for _, f := range encryptedFormats {
		out := t.TempDir()
		arc := encrypt(t, exe, out, f.file, "secret", f.args...)
		cfg := config.Default()
		cfg.Integration.SevenZipPath = exe
		cfg.PasswordBook.Passwords = []string{"wrong"}
		var stage string
		var shown []string
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: stagePrompt{stage: &stage, shown: &shown}})
		_, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], func(s string, _ int) { stage = s })
		if err != nil {
			t.Fatal(err)
		}
		waiting := i18n.T("Waiting for the password")
		if !slices.Equal(shown, []string{waiting, waiting}) {
			t.Errorf("%s: stages %q", f.name, shown)
		}
	}
}

// The prompt offers the passwords of the book unless it is disabled. When
// they were all tried (auto mode, a quick check possible) it says so.
func TestPromptChoices(t *testing.T) {
	exe := detect7z(t)
	for _, c := range []struct {
		mode     config.PasswordMode
		testable bool
	}{
		{config.PasswordAuto, false}, {config.PasswordAuto, true}, // tried and failed
		{config.PasswordManual, false}, {config.PasswordManual, true},
		{config.PasswordOff, false}, {config.PasswordOff, true},
	} {
		out := t.TempDir()
		arc := writeRAR5(t, out, "enc.rar", "secret", "a.txt", []byte("hello"), false)
		if c.testable {
			arc = encrypt(t, exe, out, "enc.7z", "secret")
		}
		cfg := config.Default()
		cfg.Integration.SevenZipPath = exe
		cfg.PasswordBook.Mode = c.mode
		cfg.PasswordBook.Passwords = []string{"a", "b"}
		var reqs []PasswordRequest
		var stages []string
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: savePrompt{answers: []string{"secret"}, reqs: &reqs}})
		_, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], func(stage string, _ int) {
			stages = append(stages, stage)
		})
		if err != nil {
			t.Fatal(err)
		}
		tried := c.mode == config.PasswordAuto && c.testable
		var want []string
		if c.mode != config.PasswordOff {
			want = cfg.PasswordBook.Passwords
		}
		if len(reqs) != 1 || !slices.Equal(reqs[0].Choices, want) || reqs[0].BookTried != tried {
			t.Errorf("%+v: requests %+v", c, reqs)
		}
		if got := slices.Contains(stages, i18n.T("Trying the password book")); got != tried {
			t.Errorf("%+v: book tried %v", c, got)
		}
	}
}

// savePrompt answers the passwords in turn, asking to save them when save is
// set, and records the requests.
type savePrompt struct {
	noPrompt
	answers []string
	save    bool
	reqs    *[]PasswordRequest
}

func (p savePrompt) Password(req PasswordRequest) (string, bool, bool) {
	*p.reqs = append(*p.reqs, req)
	return p.answers[len(*p.reqs)-1], p.save, true
}

// A typed password is saved only when asked to, only once it has worked and
// only while the book is in use (not disabled); the choice is kept for the
// retry.
func TestSavePassword(t *testing.T) {
	exe := detect7z(t)
	for _, c := range []struct {
		mode config.PasswordMode
		save bool
	}{
		{config.PasswordAuto, false}, {config.PasswordAuto, true}, {config.PasswordManual, true}, {config.PasswordOff, true},
	} {
		out := t.TempDir()
		arc := encrypt(t, exe, out, "enc.7z", "secret")
		cfg := config.Default()
		cfg.Integration.SevenZipPath = exe
		cfg.PasswordBook.Mode = c.mode
		inUse := c.mode != config.PasswordOff
		var reqs []PasswordRequest
		var saved []string
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault,
			Prompter:     savePrompt{answers: []string{"wrong", "secret"}, save: c.save, reqs: &reqs},
			SavePassword: func(pw string) { saved = append(saved, pw) }})
		if _, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil); err != nil {
			t.Fatal(err)
		}
		want := inUse && c.save
		if len(reqs) != 2 || reqs[0].Save || reqs[1].Save != want || !reqs[1].Retry ||
			reqs[0].CanSave != inUse || reqs[1].CanSave != inUse {
			t.Errorf("%+v: requests %+v", c, reqs)
		}
		var wantSaved []string
		if want {
			wantSaved = []string{"secret"}
		}
		if !slices.Equal(saved, wantSaved) {
			t.Errorf("%+v: saved %q", c, saved)
		}
		// the batch uses the saved password for the following archives
		if got := slices.Contains(cfg.PasswordBook.Passwords, "secret"); got != want {
			t.Errorf("%+v: batch book %q", c, cfg.PasswordBook.Passwords)
		}
	}
}

// Inspect tells encrypted archives: by the listing, or by encrypted names.
func TestInspectEncrypted(t *testing.T) {
	exe := detect7z(t)
	ctx := context.Background()
	for _, f := range encryptedFormats {
		arc := encrypt(t, exe, t.TempDir(), f.file, "secret", f.args...)
		set := archive.Resolve([]string{arc})[0]
		an, l, err := Inspect(ctx, exe, set, "")
		if f.name == "7z-headers" {
			if !errors.Is(err, sevenzip.ErrPassword) || !l.HeadersEncrypted {
				t.Errorf("%s: %+v, %v", f.name, l, err)
			}
			an, _, err = Inspect(ctx, exe, set, "secret")
		}
		if err != nil || !an.Encrypted {
			t.Errorf("%s: encrypted %v, %v", f.name, an.Encrypted, err)
		}
	}
	out := t.TempDir()
	mk(t, out, "plain.txt")
	arc := filepath.Join(t.TempDir(), "plain.7z")
	if err := run7z(exe, "a", arc, filepath.Join(out, "plain.txt")); err != nil {
		t.Fatal(err)
	}
	if an, _, err := Inspect(ctx, exe, archive.Resolve([]string{arc})[0], ""); err != nil || an.Encrypted {
		t.Errorf("plain: encrypted %v, %v", an.Encrypted, err)
	}
}

// A password given in the plan (typed in the preview) is saved once extracted;
// when it is wrong the user is asked with the box already checked.
func TestSavePlanPassword(t *testing.T) {
	exe := detect7z(t)
	for _, given := range []string{"secret", "wrong"} {
		out := t.TempDir()
		arc := encrypt(t, exe, out, "enc.7z", "secret", "-mhe=on")
		cfg := config.Default()
		cfg.Integration.SevenZipPath = exe
		var reqs []PasswordRequest
		var saved []string
		r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault,
			Prompter:     savePrompt{answers: []string{"secret"}, save: true, reqs: &reqs},
			SavePassword: func(pw string) { saved = append(saved, pw) }})
		plan := Plan{Password: given, SavePassword: true}
		if _, err := r.RunPlan(context.Background(), archive.Resolve([]string{arc})[0], plan, nil); err != nil {
			t.Fatal(err)
		}
		wantAsked := 0
		if given == "wrong" {
			wantAsked = 1
		}
		if len(reqs) != wantAsked || (wantAsked == 1 && !reqs[0].Save) {
			t.Errorf("given %q: requests %+v", given, reqs)
		}
		if !slices.Equal(saved, []string{"secret"}) {
			t.Errorf("given %q: saved %q", given, saved)
		}
	}
}

// stagingPrompt answers "secret" and records what had been extracted by then.
type stagingPrompt struct {
	noPrompt
	dest   string
	staged *[]string
}

func (p stagingPrompt) Password(PasswordRequest) (string, bool, bool) {
	found, _ := filepath.Glob(filepath.Join(p.dest, ".*", "*"))
	*p.staged = append(*p.staged, found...)
	return "secret", false, true
}

// encryptPart makes an archive with a plain and an encrypted file.
func encryptPart(t *testing.T, exe, dir, file string) string {
	t.Helper()
	src := t.TempDir()
	mk(t, src, "plain.txt", "secret.txt")
	arc := filepath.Join(dir, file)
	if err := run7z(exe, "a", arc, filepath.Join(src, "plain.txt")); err != nil {
		t.Fatal(err)
	}
	if err := run7z(exe, "a", "-psecret", arc, filepath.Join(src, "secret.txt")); err != nil {
		t.Fatal(err)
	}
	return arc
}

// (Partly) encrypted archives are recognized from the listing: nothing is
// extracted before there is a password.
func TestNoExtractionWithoutPassword(t *testing.T) {
	exe := detect7z(t)
	archives := map[string]func(t *testing.T, dir string) string{
		"part-7z":  func(t *testing.T, dir string) string { return encryptPart(t, exe, dir, "enc.7z") },
		"part-zip": func(t *testing.T, dir string) string { return encryptPart(t, exe, dir, "enc.zip") },
	}
	for _, f := range encryptedFormats {
		archives[f.name] = func(t *testing.T, dir string) string {
			return encrypt(t, exe, dir, f.file, "secret", f.args...)
		}
	}
	for name, create := range archives {
		for _, book := range [][]string{nil, {"wrong", "secret"}} {
			t.Run(fmt.Sprintf("%s/book=%d", name, len(book)), func(t *testing.T) {
				out := t.TempDir()
				arc := create(t, out)
				cfg := config.Default()
				cfg.Integration.SevenZipPath = exe
				cfg.PasswordBook.Passwords = book
				var staged, stages []string
				r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: stagingPrompt{dest: out, staged: &staged}})
				_, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], func(stage string, pct int) {
					if pct <= 0 {
						stages = append(stages, stage)
					}
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(staged) > 0 {
					t.Errorf("extracted before asking: %v", staged)
				}
				first := i18n.T("Waiting for the password")
				if book != nil {
					first = i18n.T("Trying the password book")
				}
				if len(stages) == 0 || stages[0] != first {
					t.Errorf("stages %v, want %q first", stages, first)
				}
			})
		}
	}
}

// When listing fails for another reason, extraction reports the error and no
// password is asked for.
func TestRunBrokenArchive(t *testing.T) {
	exe := detect7z(t)
	arc := filepath.Join(t.TempDir(), "bad.7z")
	if err := os.WriteFile(arc, []byte("not an archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Integration.SevenZipPath = exe
	cfg.PasswordBook.Passwords = []string{"secret"}
	var asked []bool
	r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: countPrompt{retries: &asked}})
	_, err := r.Run(context.Background(), archive.Resolve([]string{arc})[0], nil)
	if err == nil || errors.Is(err, ErrCanceled) || errors.Is(err, sevenzip.ErrPassword) || asked != nil {
		t.Errorf("err %v, asked %v", err, asked)
	}
}

func TestRunCanceled(t *testing.T) {
	exe := detect7z(t)
	out := t.TempDir()
	arc := encrypt(t, exe, out, "enc.7z", "secret")
	cfg := config.Default()
	cfg.Integration.SevenZipPath = exe
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var asked []bool
	r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: countPrompt{retries: &asked}})
	if _, err := r.Run(ctx, archive.Resolve([]string{arc})[0], nil); !errors.Is(err, context.Canceled) || asked != nil {
		t.Errorf("err %v, asked %v", err, asked)
	}
	if got := listTree(t, out); !reflect.DeepEqual(got, []string{"enc.7z"}) {
		t.Errorf("left behind: %v", got)
	}
}

// The user is only asked when the password book does not help, and the first
// question is not reported as a retry.
func TestRunPasswordBook(t *testing.T) {
	exe := detect7z(t)
	cases := []struct {
		name  string
		on    bool
		book  []string
		given string // password entered in the preview
		asked []bool
	}{
		{"hit", true, []string{"wrong", "secret"}, "", nil},
		{"miss", true, []string{"wrong", "bad"}, "", []bool{false}},
		{"empty", true, nil, "", []bool{false}},
		{"off", false, []string{"secret"}, "", []bool{false}},
		{"given-wrong", true, []string{"secret"}, "nope", nil},
	}
	for _, f := range encryptedFormats {
		for _, c := range cases {
			t.Run(f.name+"/"+c.name, func(t *testing.T) {
				out := t.TempDir()
				arc := encrypt(t, exe, out, f.file, "secret", f.args...)
				cfg := config.Default()
				cfg.Integration.SevenZipPath = exe
				cfg.PasswordBook.Mode = config.PasswordManual
				if c.on {
					cfg.PasswordBook.Mode = config.PasswordAuto
				}
				cfg.PasswordBook.Passwords = c.book
				var asked []bool
				r := NewRunner(Options{Config: cfg, Rule: config.RuleDefault, Prompter: countPrompt{retries: &asked}})
				if _, err := r.RunPlan(context.Background(), archive.Resolve([]string{arc})[0], Plan{Password: c.given}, nil); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(asked, c.asked) {
					t.Errorf("asked %v, want %v", asked, c.asked)
				}
				os.Remove(arc)
				want := []string{"A/", "A/-y [1].txt", "A/@x.txt", "A/empty", "A/中文/", "A/中文/z.txt"}
				if got := listTree(t, out); !reflect.DeepEqual(got, want) {
					t.Errorf("got %v", got)
				}
			})
		}
	}
}
