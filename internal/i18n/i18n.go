// Package i18n provides translations on top of github.com/nicksnyder/go-i18n.
//
// Source strings are written in English directly in the code (gettext style):
//
//	i18n.T("Extract")
//	i18n.T("Extracting {{.Done}} of {{.Total}}", "Done", 1, "Total", 3)
//	i18n.N("{{.Count}} item", "{{.Count}} items", n)
//
// English is the source and fallback language, so it needs no message file.
// Other languages live in locales/<lang>.toml, keyed by the English text
// (for plurals: the English "other" form). A unit test checks that every
// string used in the code has a translation.
package i18n

import (
	"embed"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

//go:embed locales/*.toml
var localeFS embed.FS

// Language is one selectable UI language.
type Language struct {
	Code   string // config value: "en", "zh"
	Native string // name in its own language (not translated)
	Tag    language.Tag
}

var Languages = []Language{
	{"en", "English", language.English},
	// Chinese is temporarily disabled; uncomment to offer it again.
	// {"zh", "简体中文", language.SimplifiedChinese},
}

var (
	bundle  *goi18n.Bundle
	mu      sync.RWMutex
	loc     *goi18n.Localizer
	current = "en"
)

func init() {
	bundle = goi18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("toml", toml.Unmarshal)
	entries, _ := localeFS.ReadDir("locales")
	for _, e := range entries {
		if _, err := bundle.LoadMessageFileFS(localeFS, "locales/"+e.Name()); err != nil {
			panic(err)
		}
	}
	Set("")
}

// Set selects the UI language: "en", "zh", or "" to follow the system.
func Set(code string) {
	tag := language.English
	if code == "" {
		tag = systemLanguage()
	} else {
		for _, l := range Languages {
			if l.Code == code {
				tag = l.Tag
			}
		}
	}
	tags := make([]language.Tag, len(Languages))
	for i, l := range Languages {
		tags[i] = l.Tag
	}
	_, idx, _ := language.NewMatcher(tags).Match(tag)
	mu.Lock()
	current = Languages[idx].Code
	loc = goi18n.NewLocalizer(bundle, Languages[idx].Tag.String())
	mu.Unlock()
}

// Current returns the active language code.
func Current() string {
	mu.RLock()
	defer mu.RUnlock()
	return current
}

func systemLanguage() language.Tag {
	for _, name := range preferredUILanguages() {
		if t, err := language.Parse(name); err == nil {
			return t
		}
	}
	return language.English
}

func data(kv []any) map[string]any {
	if len(kv) == 0 {
		return nil
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		if k, ok := kv[i].(string); ok {
			m[k] = kv[i+1]
		}
	}
	return m
}

// T translates an English message. kv are template key/value pairs.
func T(msg string, kv ...any) string {
	mu.RLock()
	l := loc
	mu.RUnlock()
	s, err := l.Localize(&goi18n.LocalizeConfig{
		DefaultMessage: &goi18n.Message{ID: msg, Other: msg},
		TemplateData:   data(kv),
	})
	if err != nil {
		return msg
	}
	return s
}

// N translates a message with plural forms. The count is available to the
// template as {{.Count}}.
func N(one, other string, count int, kv ...any) string {
	mu.RLock()
	l := loc
	mu.RUnlock()
	d := data(kv)
	if d == nil {
		d = map[string]any{}
	}
	d["Count"] = count
	s, err := l.Localize(&goi18n.LocalizeConfig{
		DefaultMessage: &goi18n.Message{ID: other, One: one, Other: other},
		PluralCount:    count,
		TemplateData:   d,
	})
	if err != nil {
		return strings.ReplaceAll(other, "{{.Count}}", "?")
	}
	return s
}

// M marks a string for translation without translating it (for tables that
// are translated later with T). It returns msg unchanged.
func M(msg string) string { return msg }
