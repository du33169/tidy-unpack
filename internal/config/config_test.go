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
    "language": ""
  },
  "integration": {
    "sevenZipPath": "C:\\Program Files\\7-Zip\\7z.exe"
  },
  "behavior": {
    "deleteArchiveAfterExtract": false,
    "extractNestedArchives": true,
    "onConflict": "ask"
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
	if c.UI.Language != "zh" || !reflect.DeepEqual(c.PasswordBook, Default().PasswordBook) {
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
