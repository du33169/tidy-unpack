package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// sourceMessages collects the English source strings passed to T, M and N
// (as bare identifiers or i18n.X) in all non-test Go files of the module.
func sourceMessages(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..")
	msgs := map[string]string{} // message -> position
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); strings.HasPrefix(n, ".") && path != root || n == "bin" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				if x, ok := fn.X.(*ast.Ident); ok && x.Name == "i18n" {
					name = fn.Sel.Name
				}
			}
			idx := map[string]int{"T": 0, "M": 0, "N": 1}[name]
			if name != "T" && name != "M" && name != "N" || len(call.Args) <= idx {
				return true
			}
			lit, ok := call.Args[idx].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err == nil {
				msgs[s] = fset.Position(lit.Pos()).String()
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return msgs
}

var rePlaceholder = regexp.MustCompile(`\{\{\.\w+\}\}`)

func placeholders(s string) string {
	p := rePlaceholder.FindAllString(s, -1)
	sort.Strings(p)
	return strings.Join(p, ",")
}

func TestTranslationsComplete(t *testing.T) {
	msgs := sourceMessages(t)
	if len(msgs) < 50 {
		t.Fatalf("found only %d messages; scanner broken?", len(msgs))
	}
	entries, _ := os.ReadDir("locales")
	for _, e := range entries {
		var tr map[string]string
		if _, err := toml.DecodeFile(filepath.Join("locales", e.Name()), &tr); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		var missing []string
		for m, pos := range msgs {
			v, ok := tr[m]
			if !ok {
				missing = append(missing, strconv.Quote(m)+" = \"\"  # "+pos)
				continue
			}
			if placeholders(v) != placeholders(m) {
				t.Errorf("%s: placeholders differ for %q", e.Name(), m)
			}
		}
		sort.Strings(missing)
		for _, m := range missing {
			t.Errorf("%s: missing %s", e.Name(), m)
		}
		for k := range tr {
			if _, ok := msgs[k]; !ok {
				t.Errorf("%s: unused entry %q", e.Name(), k)
			}
		}
	}
}

func TestLocalize(t *testing.T) {
	defer Set("")
	Set("en")
	if got := N("{{.Count}} archive", "{{.Count}} archives", 1); got != "1 archive" {
		t.Errorf("en plural one: %q", got)
	}
	if got := N("{{.Count}} archive", "{{.Count}} archives", 3); got != "3 archives" {
		t.Errorf("en plural other: %q", got)
	}
	if got := T("Extracting {{.Current}} of {{.Total}}", "Current", 1, "Total", 2); got != "Extracting 1 of 2" {
		t.Errorf("en template: %q", got)
	}
	// Chinese is temporarily disabled; uncomment the block to test it again.
	// Set("zh")
	// if Current() != "zh" || T("Extract") == "Extract" {
	// 	t.Errorf("zh not applied: %q", T("Extract"))
	// }
	// if got := N("{{.Count}} archive", "{{.Count}} archives", 3); !strings.Contains(got, "3") {
	// 	t.Errorf("zh plural: %q", got)
	// }
	Set("zh-TW") // unknown code falls back to English
	if Current() != "en" {
		t.Errorf("fallback: %s", Current())
	}
}
