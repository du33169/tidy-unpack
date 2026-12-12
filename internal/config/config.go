// Package config holds the user settings that control extraction behaviour.
// The settings file lives next to the executable (tidy-unpack.json).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/i18n"
)

const FileName = appinfo.ID + ".json"

// Version is the settings file format version. Bump it on every incompatible
// layout change; files with another version are not migrated but replaced by
// the defaults.
const Version = 1

// Rule is the auto extraction rule: how "Auto extract" lays out the content.
type Rule string

const (
	RuleDefault Rule = "default"  // the tidiest choice per content shape (DefaultAction)
	RuleParent  Rule = "parent"   // always create a parent folder named after the archive
	RuleHere    Rule = "here"     // extract here: content as it is, no parent folder
	RuleAsk     Rule = "ask"      // ask every time
	RulePerType Rule = "per-type" // per content shape, see Config.Rule.PerType …
)

// Rules lists every valid Rule.
var Rules = []Rule{RuleDefault, RuleParent, RuleHere, RuleAsk, RulePerType}

// Action is what to do for one content shape.
//
// Every action is expressed in terms of the "wrapper chain": the archive-name
// level followed by the chain of single directories inside the archive
// (A, A/B, A/B/C ...). An action decides which of those levels are kept.
type Action string

const (
	ActParent     Action = "parent"      // archive-name parent folder, content kept as is
	ActHere       Action = "here"        // content as it is, no parent folder
	ActNoFolders  Action = "no-folders"  // drop every wrapper level (folder shapes)
	ActParentOnly Action = "parent-only" // nested: archive-name folder only, drop the chain
	ActTopOnly    Action = "top-only"    // nested: top content folder only, drop the rest
	ActAsk        Action = "ask"         // ask the user
)

// Conflict is the user's answer when the destination already exists. It is
// not a setting: conflicts are always asked.
type Conflict string

const (
	ConflictRename    Conflict = "rename"    // "name (1)"
	ConflictOverwrite Conflict = "overwrite" // merge, replace files
	ConflictSkip      Conflict = "skip"      // merge, keep existing files
	ConflictReplace   Conflict = "replace"   // recycle the old one, then move
)

// Shape is the classification of an archive's content.
type Shape int

const (
	ShapeSingleFile Shape = iota // one file
	ShapeSingleDir               // one folder (with several entries)
	ShapeNested                  // folder containing a single folder ...
	ShapeMultiple                // several files or folders
)

// ---- per shape / per action tables ---------------------------------------

// option is one action offered for a shape, with what the shape's sample
// content of x.zip becomes in the destination ("" for ActAsk).
type option struct {
	act    Action
	result string
}

type shapeInfo struct {
	name     string   // English, translate with i18n.T
	sample   string   // sample content of x.zip (not translated)
	def      Action   // the smart choice used by RuleDefault
	hereDesc string   // shape specific description of ActHere, "" = generic
	options  []option // in display order
}

var shapes = [...]shapeInfo{
	ShapeSingleFile: {
		name: i18n.M("a single file"), sample: "file.txt", def: ActHere,
		options: []option{{ActParent, "x/file.txt"}, {ActHere, "file.txt"}, {ActAsk, ""}},
	},
	ShapeSingleDir: {
		name: i18n.M("a single folder"), sample: "A/{…}", def: ActHere,
		hereDesc: i18n.M("Keep the content folder as it is"),
		options:  []option{{ActParent, "x/A/{…}"}, {ActHere, "A/{…}"}, {ActNoFolders, "{…}"}, {ActAsk, ""}},
	},
	ShapeNested: {
		name: i18n.M("nested folders"), sample: "A/B/…/{…}", def: ActTopOnly,
		hereDesc: i18n.M("Keep the nested folders as they are"),
		options: []option{
			{ActParent, "x/A/B/…/{…}"}, {ActHere, "A/B/…/{…}"}, {ActNoFolders, "{…}"},
			{ActParentOnly, "x/{…}"}, {ActTopOnly, "A/{…}"}, {ActAsk, ""},
		},
	},
	ShapeMultiple: {
		name: i18n.M("multiple files or folders"), sample: "{a, b, C/}", def: ActParent,
		options: []option{{ActParent, "x/{a, b, C/}"}, {ActHere, "{a, b, C/}"}, {ActAsk, ""}},
	},
}

// info returns the table entry of s; unknown shapes count as ShapeMultiple.
func (s Shape) info() *shapeInfo {
	if s < 0 || int(s) >= len(shapes) {
		s = ShapeMultiple
	}
	return &shapes[s]
}

func (s Shape) option(a Action) (option, bool) {
	i := slices.IndexFunc(s.info().options, func(o option) bool { return o.act == a })
	if i < 0 {
		return option{}, false
	}
	return s.info().options[i], true
}

type actionInfo struct{ label, desc string } // English, translate with i18n.T

var actions = map[Action]actionInfo{
	ActParent: {i18n.M("Create parent folder"),
		i18n.M("Put the content into a new folder named after the archive")},
	ActHere: {i18n.M("Extract here"),
		i18n.M("Put the content straight into the destination")},
	ActNoFolders: {i18n.M("No folders"),
		i18n.M("Drop the content folders; their items go straight into the destination")},
	ActParentOnly: {i18n.M("Only create parent folder"),
		i18n.M("New folder named after the archive; the nested folders are dropped")},
	ActTopOnly: {i18n.M("Only keep top folder"),
		i18n.M("Keep the top folder only; the inner nested folders are dropped")},
	ActAsk: {i18n.M("Ask every time"),
		i18n.M("Show the content tree every time and choose which levels to keep")},
}

func (s Shape) String() string { return s.info().name }

// ActionsFor lists the actions available for a content shape, in display order.
func ActionsFor(s Shape) []Action {
	opts := s.info().options
	acts := make([]Action, len(opts))
	for i, o := range opts {
		acts[i] = o.act
	}
	return acts
}

// ValidAction reports whether a is offered for shape s.
func ValidAction(s Shape, a Action) bool {
	_, ok := s.option(a)
	return ok
}

// ActionLabel is the short English label (translate with i18n.T) of an action.
func ActionLabel(a Action) string {
	if ai, ok := actions[a]; ok {
		return ai.label
	}
	return string(a)
}

// ActionDesc is the English description (translate with i18n.T) of an action for a shape.
func ActionDesc(s Shape, a Action) string {
	if a == ActHere && s.info().hereDesc != "" {
		return s.info().hereDesc
	}
	return actions[a].desc
}

// ShapeSample is a sample content of an archive x.zip for a shape
// (not translated), used in hints and examples.
func ShapeSample(s Shape) string { return s.info().sample }

// ActionResult is what ShapeSample(s) of x.zip becomes in the destination
// with action a (not translated); "" for ActAsk.
func ActionResult(s Shape, a Action) string {
	o, _ := s.option(a)
	return o.result
}

// DefaultAction is the smart choice used by RuleDefault.
func DefaultAction(s Shape) Action { return s.info().def }

// ---- config file ----------------------------------------------------------

// Config is persisted as JSON, grouped in nested sections.
type Config struct {
	Version      int                  `json:"version"` // always Version, see Load
	UI           UISettings           `json:"ui"`
	Integration  IntegrationSettings  `json:"integration"`
	Behavior     BehaviorSettings     `json:"behavior"`
	Rule         RuleSettings         `json:"rule"`
	PasswordBook PasswordBookSettings `json:"passwordBook"`
	Log          LogSettings          `json:"log"`

	path  string
	known []string // the passwords in the file when it was last read or written
}

// UISettings are the interface preferences.
type UISettings struct {
	Language string `json:"language"` // "" = follow system, "en", "zh"
	Theme    Theme  `json:"theme"`
}

// Theme is the color scheme of the interface.
type Theme string

const (
	ThemeSystem Theme = "system" // follow the Windows app mode (light / dark)
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

// Themes lists every valid Theme, in display order.
var Themes = []Theme{ThemeSystem, ThemeLight, ThemeDark}

// IntegrationSettings describe external tools.
type IntegrationSettings struct {
	SevenZipPath string `json:"sevenZipPath"`
}

// BehaviorSettings control what happens around an extraction.
type BehaviorSettings struct {
	DeleteArchiveAfterExtract bool `json:"deleteArchiveAfterExtract"`
	// ExtractNestedArchives (continuous extraction): when a run ends with a
	// single archive (archive.NestedExtensions) put directly in the
	// destination, a new complete run is started on it, e.g.
	// x.tar.gz → x.tar → content.
	ExtractNestedArchives bool `json:"extractNestedArchives"`
}

// LogSettings control the log file (see package logx).
type LogSettings struct {
	// Enabled writes a log file per process to <exe dir>/logs. Off by default.
	Enabled bool `json:"enabled"`
}

// RuleSettings is the auto extraction rule and its per-shape actions.
type RuleSettings struct {
	Global  Rule           `json:"global"`
	PerType PerTypeActions `json:"perType"` // used when Global is RulePerType
}

// PerTypeActions holds the action chosen for each content shape.
type PerTypeActions struct {
	SingleFile    Action `json:"singleFile"`
	SingleFolder  Action `json:"singleFolder"`
	NestedFolders Action `json:"nestedFolders"`
	MultipleItems Action `json:"multipleItems"`
}

// PasswordBookSettings are the saved passwords (plain text), tried on an
// encrypted archive before asking the user, or offered when asking.
type PasswordBookSettings struct {
	Passwords      []string     `json:"passwords"`
	Mode           PasswordMode `json:"mode"`
	MaxConcurrency int          `json:"maxConcurrency"` // passwords tried at the same time (auto), 1..MaxPasswordConcurrency
}

// PasswordMode is how the password book is used.
type PasswordMode string

const (
	PasswordOff PasswordMode = "disabled"
	// PasswordAuto tries the passwords before asking, where a password can be
	// checked quickly; elsewhere they are offered in a drop-down list.
	PasswordAuto PasswordMode = "auto"
	// PasswordManual only offers the passwords in a drop-down list.
	PasswordManual PasswordMode = "manual"
)

// PasswordModes lists every valid PasswordMode.
var PasswordModes = []PasswordMode{PasswordOff, PasswordAuto, PasswordManual}

// AutoTry reports whether the passwords are tried before asking.
func (b PasswordBookSettings) AutoTry() bool { return b.Mode == PasswordAuto }

// InUse reports whether the password book is used at all; then the passwords
// it has not tried are offered when asking, and adding one is offered.
func (b PasswordBookSettings) InUse() bool { return b.Mode == PasswordAuto || b.Mode == PasswordManual }

// MaxPasswordConcurrency is the upper limit of PasswordBookSettings.MaxConcurrency.
const MaxPasswordConcurrency = 64

// Default returns the built-in defaults. 7-Zip path is intentionally empty so
// the first-run wizard kicks in.
func Default() *Config {
	return &Config{
		Version: Version,
		UI:      UISettings{Theme: ThemeSystem},
		Behavior: BehaviorSettings{
			ExtractNestedArchives: true,
		},
		Rule: RuleSettings{
			Global: RuleDefault,
			PerType: PerTypeActions{
				SingleFile:    DefaultAction(ShapeSingleFile),
				SingleFolder:  DefaultAction(ShapeSingleDir),
				NestedFolders: DefaultAction(ShapeNested),
				MultipleItems: DefaultAction(ShapeMultiple),
			},
		},
		PasswordBook: PasswordBookSettings{
			Passwords:      []string{},
			Mode:           PasswordAuto,
			MaxConcurrency: 4,
		},
	}
}

// DefaultPath returns <exe dir>/tidy-unpack.json.
func DefaultPath() string {
	exe, err := os.Executable()
	if err != nil {
		return FileName
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return filepath.Join(filepath.Dir(exe), FileName)
}

// Key identifies the settings file at path (case-insensitive, absolute),
// for names shared by the instances using it.
func Key(path string) string {
	if p, err := filepath.Abs(path); err == nil {
		path = p
	}
	h := fnv.New64a()
	h.Write([]byte(strings.ToLower(path)))
	return fmt.Sprintf("%016x", h.Sum64())
}

// Load reads the config file; a missing file yields defaults, an unreadable
// one yields defaults and the error.
func Load(path string) (*Config, error) {
	defer lock(path)()
	c, err := load(path)
	if err == nil {
		c.known = slices.Clone(c.PasswordBook.Passwords)
	}
	return c, err
}

// load is Load without the lock.
func load(path string) (*Config, error) {
	c := Default()
	c.path = path
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	// another format version (or none: a pre-versioning file) is not
	// migrated, the defaults are used instead
	var probe struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(b, &probe); err == nil && probe.Version != Version {
		return c, fmt.Errorf("unsupported settings version %d (expected %d)", probe.Version, Version)
	}
	if err := json.Unmarshal(b, c); err != nil {
		// a type error leaves c partially decoded: fall back to pure defaults
		d := Default()
		d.path = path
		return d, err
	}
	c.normalize()
	return c, nil
}

func (c *Config) Path() string { return c.path }

// Save writes the whole config: the main window's, the only instance that
// changes the settings. Passwords other instances (task windows) added to the
// file since c last read or wrote it are kept, and added to c.
func (c *Config) Save() error {
	defer lock(c.path)()
	if d, err := load(c.path); err == nil {
		for _, pw := range d.PasswordBook.Passwords {
			if !slices.Contains(c.known, pw) && !slices.Contains(c.PasswordBook.Passwords, pw) {
				c.PasswordBook.Passwords = append(c.PasswordBook.Passwords, pw)
			}
		}
	}
	if err := c.write(); err != nil {
		slog.Error("saving the settings failed", "path", c.path, "err", err)
		return err
	}
	slog.Debug("settings saved", "path", c.path)
	c.known = slices.Clone(c.PasswordBook.Passwords)
	return nil
}

// Update applies f to c and to the file, whose other settings are kept: for
// task windows, which must not write back the settings they read at start.
// An unreadable file is not overwritten.
func (c *Config) Update(f func(*Config)) error {
	f(c)
	defer lock(c.path)()
	d, err := load(c.path)
	if err != nil {
		slog.Warn("settings not updated: the file cannot be read", "path", c.path, "err", err)
		return err
	}
	f(d)
	if err := d.write(); err != nil {
		slog.Error("updating the settings failed", "path", c.path, "err", err)
		return err
	}
	slog.Debug("settings updated", "path", c.path)
	return nil
}

// write writes the config atomically, through a temporary file of its own.
func (c *Config) write() error {
	c.normalize()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(c.path), filepath.Base(c.path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), c.path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// Clone returns a copy (sharing the file path).
func (c *Config) Clone() *Config {
	n := *c
	n.PasswordBook.Passwords = slices.Clone(c.PasswordBook.Passwords)
	n.known = slices.Clone(c.known)
	return &n
}

// oneOf returns v if it is one of allowed, else def.
func oneOf[T comparable](v, def T, allowed []T) T {
	if slices.Contains(allowed, v) {
		return v
	}
	return def
}

// normalize replaces invalid values with the defaults.
func (c *Config) normalize() {
	d := Default()
	c.Version = Version
	c.Rule.Global = oneOf(c.Rule.Global, d.Rule.Global, Rules)
	if !slices.ContainsFunc(i18n.Languages, func(l i18n.Language) bool { return l.Code == c.UI.Language }) {
		c.UI.Language = "" // follow the system
	}
	c.UI.Theme = oneOf(c.UI.Theme, d.UI.Theme, Themes)
	for _, s := range []Shape{ShapeSingleFile, ShapeSingleDir, ShapeNested, ShapeMultiple} {
		a := c.ShapeAction(s)
		*a = oneOf(*a, DefaultAction(s), ActionsFor(s))
	}
	b := &c.PasswordBook
	b.Mode = oneOf(b.Mode, d.PasswordBook.Mode, PasswordModes)
	if b.MaxConcurrency < 1 {
		b.MaxConcurrency = d.PasswordBook.MaxConcurrency
	}
	b.MaxConcurrency = min(b.MaxConcurrency, MaxPasswordConcurrency)
	b.Passwords = cleanPasswords(b.Passwords)
}

// cleanPasswords drops empty and repeated passwords, keeping the order. The
// result is never nil (it is saved as [], not null).
func cleanPasswords(in []string) []string {
	out := make([]string, 0, len(in))
	for _, p := range in {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Resolve returns the action for a shape under the given rule.
func (c *Config) Resolve(p Rule, s Shape) Action {
	switch p {
	case RuleDefault:
		return DefaultAction(s)
	case RuleParent:
		return ActParent
	case RuleHere:
		return ActHere
	case RuleAsk:
		return ActAsk
	}
	return *c.ShapeAction(s)
}

// ShapeAction returns a pointer to the per-shape field (for the settings UI).
func (c *Config) ShapeAction(s Shape) *Action {
	switch s {
	case ShapeSingleFile:
		return &c.Rule.PerType.SingleFile
	case ShapeSingleDir:
		return &c.Rule.PerType.SingleFolder
	case ShapeNested:
		return &c.Rule.PerType.NestedFolders
	default:
		return &c.Rule.PerType.MultipleItems
	}
}
