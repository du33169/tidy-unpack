package logx

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSetEnabled(t *testing.T) {
	slog.Debug("before: discarded")
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if !Enabled() {
		t.Fatal("not enabled")
	}
	p := path
	t.Cleanup(func() { os.RemoveAll(Dir()) })
	if filepath.Dir(p) != Dir() {
		t.Fatalf("log file %s is not in %s", p, Dir())
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d(_\d+)?\.log$`).MatchString(filepath.Base(p)) {
		t.Fatalf("unexpected file name %s", filepath.Base(p))
	}
	slog.Debug("a debug line")
	slog.Info("an info line")
	slog.Warn("a warn line")
	slog.Error("an error line")
	if err := SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	slog.Info("after: discarded")
	// turned on again: the same file is appended to
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if path != p {
		t.Fatalf("new file %s, want %s", path, p)
	}
	slog.Info("again")
	SetEnabled(false)

	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		`level=DEBUG msg="a debug line"`, `level=INFO msg="an info line"`,
		`level=WARN msg="a warn line"`, `level=ERROR msg="an error line"`, `msg=again`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("log lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "discarded") {
		t.Errorf("logged while off:\n%s", s)
	}
}
