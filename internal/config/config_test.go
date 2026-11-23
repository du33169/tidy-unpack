package config

import (
	"os"
	"path/filepath"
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
	if *l != *c {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", *l, *c)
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
			if *c != *d {
				t.Fatalf("expected defaults, got %+v", *c)
			}
		})
	}
}
