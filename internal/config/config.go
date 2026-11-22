// Package config holds the user settings that control extraction behaviour.
// The settings file lives next to the executable (tidy-unpack.json).
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"tidyunpack/internal/i18n"
)

const FileName = "tidy-unpack.json"

// Policy is the global extraction strategy.
type Policy string

const (
	PolicyAuto        Policy = "auto"    // smart
	PolicyKeepArchive Policy = "archive" // always keep the archive-name top folder
	PolicyFlatten     Policy = "flatten" // always flatten
	PolicyAsk         Policy = "ask"     // always ask
	PolicyCustom      Policy = "custom"  // per content shape
)

// Action is what to do for one content shape.
//
// Every action is expressed in terms of the "wrapper chain": the archive-name
// level followed by the chain of single directories inside the archive
// (A, A/B, A/B/C ...). An action decides which of those levels are kept.
type Action string

const (
	ActArchive        Action = "archive"         // archive-name top folder, content kept as is
	ActContent        Action = "content"         // keep the content folders only
	ActFlatten        Action = "flatten"         // drop every wrapper level
	ActArchiveFlatten Action = "archive_flatten" // nested: archive-name folder only, flatten the rest
	ActContentTop     Action = "content_top"     // nested: top content folder only, flatten the rest
	ActAsk            Action = "ask"             // ask the user
)

// Conflict says what to do when the destination already exists.
type Conflict string

const (
	ConflictAsk       Conflict = "ask"       // ask the user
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

func (s Shape) String() string {
	switch s {
	case ShapeSingleFile:
		return i18n.M("a single file")
	case ShapeSingleDir:
		return i18n.M("a single folder")
	case ShapeNested:
		return i18n.M("nested folders")
	default:
		return i18n.M("multiple files or folders")
	}
}

// Config is persisted as JSON.
type Config struct {
	Language       string   `json:"language"` // "" = follow system, "en", "zh"
	SevenZipPath   string   `json:"sevenZipPath"`
	DeleteOriginal bool     `json:"deleteOriginal"`
	Conflict       Conflict `json:"conflict"`
	Policy         Policy   `json:"policy"`
	SingleFile     Action   `json:"singleFile"`
	SingleDir      Action   `json:"singleDir"`
	Nested         Action   `json:"nested"`
	Multiple       Action   `json:"multiple"`

	path string
}

// Default returns the built-in defaults. 7-Zip path is intentionally empty so
// the first-run wizard kicks in.
func Default() *Config {
	return &Config{
		Conflict:   ConflictAsk,
		Policy:     PolicyAuto,
		SingleFile: ActFlatten,
		SingleDir:  ActContent,
		Nested:     ActContentTop,
		Multiple:   ActArchive,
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

// Load reads the config file; a missing file yields defaults.
func Load(path string) (*Config, error) {
	c := Default()
	c.path = path
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return c, err
	}
	c.path = path
	c.normalize()
	return c, nil
}

func (c *Config) Path() string { return c.path }

// Save writes the config atomically.
func (c *Config) Save() error {
	c.normalize()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Clone returns a copy (sharing the file path).
func (c *Config) Clone() *Config {
	n := *c
	return &n
}

func (c *Config) normalize() {
	d := Default()
	if !validPolicy(c.Policy) {
		c.Policy = d.Policy
	}
	switch c.Language {
	case "", "en", "zh":
	default:
		c.Language = ""
	}
	if !validConflict(c.Conflict) {
		c.Conflict = d.Conflict
	}
	fix := func(a *Action, s Shape, def Action) {
		if !ValidAction(s, *a) {
			*a = def
		}
	}
	fix(&c.SingleFile, ShapeSingleFile, d.SingleFile)
	fix(&c.SingleDir, ShapeSingleDir, d.SingleDir)
	fix(&c.Nested, ShapeNested, d.Nested)
	fix(&c.Multiple, ShapeMultiple, d.Multiple)
}

func validPolicy(p Policy) bool {
	switch p {
	case PolicyAuto, PolicyKeepArchive, PolicyFlatten, PolicyAsk, PolicyCustom:
		return true
	}
	return false
}

func validConflict(c Conflict) bool {
	switch c {
	case ConflictAsk, ConflictRename, ConflictOverwrite, ConflictSkip, ConflictReplace:
		return true
	}
	return false
}

// ActionsFor lists the actions available for a content shape, in display order.
func ActionsFor(s Shape) []Action {
	switch s {
	case ShapeSingleDir:
		return []Action{ActArchive, ActContent, ActFlatten, ActAsk}
	case ShapeNested:
		return []Action{ActArchive, ActContent, ActFlatten, ActArchiveFlatten, ActContentTop, ActAsk}
	default: // single file, multiple
		return []Action{ActArchive, ActFlatten, ActAsk}
	}
}

// ValidAction reports whether a is offered for shape s.
func ValidAction(s Shape, a Action) bool {
	for _, x := range ActionsFor(s) {
		if x == a {
			return true
		}
	}
	return false
}

// ActionLabel is the short English label (translate with i18n.T) of an action for a shape.
func ActionLabel(s Shape, a Action) string {
	switch a {
	case ActArchive:
		return i18n.M("Archive folder")
	case ActContent:
		if s == ShapeNested {
			return i18n.M("As is")
		}
		return i18n.M("Content folder")
	case ActFlatten:
		return i18n.M("Flatten")
	case ActArchiveFlatten:
		return i18n.M("Archive folder + flatten")
	case ActContentTop:
		return i18n.M("Top folder + flatten")
	case ActAsk:
		return i18n.M("Ask")
	}
	return string(a)
}

// ActionDesc is the English description (translate with i18n.T) of an action for a shape.
func ActionDesc(s Shape, a Action) string {
	switch a {
	case ActArchive:
		if s == ShapeSingleDir || s == ShapeNested {
			return i18n.M("Archive name as top folder, keep content folders")
		}
		return i18n.M("Keep the archive name as top folder")
	case ActContent:
		if s == ShapeNested {
			return i18n.M("Keep content folders as they are")
		}
		return i18n.M("Keep the content folder only")
	case ActFlatten:
		return i18n.M("Drop every single-folder wrapper; content goes straight into the destination")
	case ActArchiveFlatten:
		return i18n.M("Archive name as top folder, flatten the rest")
	case ActContentTop:
		return i18n.M("Keep the top content folder, flatten the rest")
	case ActAsk:
		return i18n.M("Show the content tree every time and choose which levels to keep")
	}
	return ""
}

// AutoAction is the smart choice used by PolicyAuto.
func AutoAction(s Shape) Action {
	switch s {
	case ShapeSingleFile:
		return ActFlatten
	case ShapeSingleDir:
		return ActContent
	case ShapeNested:
		return ActContentTop
	default:
		return ActArchive
	}
}

// Resolve returns the action for a shape under the given policy.
func (c *Config) Resolve(p Policy, s Shape) Action {
	switch p {
	case PolicyAuto:
		return AutoAction(s)
	case PolicyKeepArchive:
		return ActArchive
	case PolicyFlatten:
		return ActFlatten
	case PolicyAsk:
		return ActAsk
	}
	return *c.ShapeAction(s)
}

// ShapeAction returns a pointer to the per-shape field (for the settings UI).
func (c *Config) ShapeAction(s Shape) *Action {
	switch s {
	case ShapeSingleFile:
		return &c.SingleFile
	case ShapeSingleDir:
		return &c.SingleDir
	case ShapeNested:
		return &c.Nested
	default:
		return &c.Multiple
	}
}
