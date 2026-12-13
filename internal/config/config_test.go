package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSaveLoadNestedLayout(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	c := Default()
	c.path = p
	c.Integration.SevenZipPath = `C:\Program Files\7-Zip\7z.exe`
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "version": 1,
  "ui": {
    "language": "",
    "theme": "system"
  },
  "integration": {
    "sevenZipPath": "C:\\Program Files\\7-Zip\\7z.exe"
  },
  "behavior": {
    "deleteArchiveAfterExtract": false,
    "extractNestedArchives": true
  },
  "rule": {
    "global": "default",
    "perType": {
      "singleFile": "here",
      "singleFolder": "here",
      "nestedFolders": "top-only",
      "multipleItems": "parent"
    }
  },
  "passwordBook": {
    "passwords": [],
    "mode": "auto",
    "maxConcurrency": 4
  },
  "log": {
    "enabled": false
  }
}`
	if got := strings.TrimSpace(string(b)); got != want {
		t.Fatalf("unexpected JSON:\n%s", got)
	}

	l, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	c.path = p
	if !reflect.DeepEqual(l, c) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", *l, *c)
	}
}

// A settings file from before the password book gets its defaults.
func TestPasswordBookDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte(`{"version": 1, "ui": {"language": "zh"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	// Chinese is temporarily disabled, so "zh" falls back to the system.
	if c.UI.Language != "" || !reflect.DeepEqual(c.PasswordBook, Default().PasswordBook) {
		t.Fatalf("got %+v", c)
	}
}

func TestPasswordBookNormalize(t *testing.T) {
	for in, want := range map[int]int{-1: 4, 0: 4, 1: 1, 6: 6, 1000: MaxPasswordConcurrency} {
		c := Default()
		c.PasswordBook.MaxConcurrency = in
		c.PasswordBook.Passwords = []string{"b", "", "a", "b", " a"}
		c.normalize()
		if got := c.PasswordBook.MaxConcurrency; got != want {
			t.Errorf("concurrency %d: got %d, want %d", in, got, want)
		}
		if got := c.PasswordBook.Passwords; !slices.Equal(got, []string{"b", "a", " a"}) {
			t.Errorf("passwords: %q", got)
		}
	}
	c := Default()
	c.PasswordBook.Passwords = nil // "passwords": null
	if c.normalize(); c.PasswordBook.Passwords == nil {
		t.Error("nil passwords are kept")
	}
	for in, want := range map[PasswordMode]PasswordMode{"": PasswordAuto, "on": PasswordAuto,
		PasswordOff: PasswordOff, PasswordManual: PasswordManual} {
		c.PasswordBook.Mode = in
		if c.normalize(); c.PasswordBook.Mode != want {
			t.Errorf("mode %q: got %q", in, c.PasswordBook.Mode)
		}
	}
}

// The theme follows the system unless set to one of the known themes; a file
// from before the setting follows the system too.
func TestThemeNormalize(t *testing.T) {
	c := Default()
	for in, want := range map[Theme]Theme{"": ThemeSystem, "blue": ThemeSystem,
		ThemeSystem: ThemeSystem, ThemeLight: ThemeLight, ThemeDark: ThemeDark} {
		c.UI.Theme = in
		if c.normalize(); c.UI.Theme != want {
			t.Errorf("theme %q: got %q", in, c.UI.Theme)
		}
	}
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte(`{"version": 1, "ui": {"language": "zh"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if l, err := Load(p); err != nil || l.UI.Theme != ThemeSystem {
		t.Fatalf("got %q, %v", l.UI.Theme, err)
	}
}

func TestCloneOwnsPasswords(t *testing.T) {
	c := Default()
	c.PasswordBook.Passwords = []string{"a"}
	n := c.Clone()
	c.PasswordBook.Passwords[0] = "changed"
	if n.PasswordBook.Passwords[0] != "a" {
		t.Error("the clone shares the password list")
	}
}

func TestLoadRejectsOtherVersion(t *testing.T) {
	for name, content := range map[string]string{
		"missing": `{"ui": {"language": "zh"}}`,
		"old":     `{"language": "zh", "rule": "here"}`,
		"newer":   `{"version": 2, "ui": {"language": "zh"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), FileName)
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			c, err := Load(p)
			if err == nil {
				t.Fatal("expected a version error")
			}
			d := Default()
			d.path = p
			if !reflect.DeepEqual(c, d) {
				t.Fatalf("expected defaults, got %+v", *c)
			}
		})
	}
}

// The main window saves all of its settings, a task window only what it
// changes; passwords a task window adds are kept by the main window's next
// save, and passwords the main window removed are not brought back.
func TestSaveAndUpdateBetweenInstances(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, FileName)
	c := Default()
	c.path = p
	c.PasswordBook.Passwords = []string{"a", "b"}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	main, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	task, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}

	main.Rule.Global = RuleHere
	main.PasswordBook.Passwords = []string{"b"} // "a" removed
	if err := main.Save(); err != nil {
		t.Fatal(err)
	}
	if err := task.Update(func(c *Config) { c.PasswordBook.Passwords = append(c.PasswordBook.Passwords, "c") }); err != nil {
		t.Fatal(err)
	}
	if got := task.PasswordBook.Passwords; !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("task window's own passwords %q", got)
	}
	main.Behavior.DeleteArchiveAfterExtract = true
	if err := main.Save(); err != nil {
		t.Fatal(err)
	}
	if got := main.PasswordBook.Passwords; !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("main window's passwords %q", got)
	}

	d, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if d.Rule.Global != RuleHere || !d.Behavior.DeleteArchiveAfterExtract ||
		!slices.Equal(d.PasswordBook.Passwords, []string{"b", "c"}) {
		t.Errorf("file: rule %q, delete %v, passwords %q", d.Rule.Global, d.Behavior.DeleteArchiveAfterExtract, d.PasswordBook.Passwords)
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(tmp) > 0 {
		t.Errorf("temporary files left: %q", tmp)
	}
}

// A task window does not overwrite a settings file it cannot read.
func TestUpdateKeepsUnreadableFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, _ := Load(p)
	if err := c.Update(func(c *Config) { c.Integration.SevenZipPath = "7z.exe" }); err == nil {
		t.Error("no error")
	}
	if b, _ := os.ReadFile(p); string(b) != "{broken" {
		t.Errorf("file overwritten: %q", b)
	}
	if c.Integration.SevenZipPath != "7z.exe" {
		t.Error("not applied in memory")
	}
}

func TestKeyIgnoresCase(t *testing.T) {
	if Key(`C:\Apps\Tidy\tidy-unpack.json`) != Key(`c:\apps\tidy\TIDY-UNPACK.json`) {
		t.Error("keys differ")
	}
	if Key(`C:\a\tidy-unpack.json`) == Key(`C:\b\tidy-unpack.json`) {
		t.Error("same key for two files")
	}
}
