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

// Rule is the auto extraction rule: how "Auto extract" lays out the content.
type Rule string

const (
	RuleDefault Rule = "default"  // the tidiest choice per content shape (DefaultAction)
	RuleParent  Rule = "parent"   // always create a parent folder named after the archive
	RuleHere    Rule = "here"     // extract here: content as it is, no parent folder
	RuleAsk     Rule = "ask"      // ask every time
	RulePerType Rule = "per-type" // per content shape, see Config.SingleFile …
)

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
	Rule           Rule     `json:"rule"`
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
		Rule:       RuleDefault,
		SingleFile: ActHere,
		SingleDir:  ActHere,
		Nested:     ActTopOnly,
		Multiple:   ActParent,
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
	if !validRule(c.Rule) {
		c.Rule = d.Rule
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

func validRule(p Rule) bool {
	switch p {
	case RuleDefault, RuleParent, RuleHere, RuleAsk, RulePerType:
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
		return []Action{ActParent, ActHere, ActNoFolders, ActAsk}
	case ShapeNested:
		return []Action{ActParent, ActHere, ActNoFolders, ActParentOnly, ActTopOnly, ActAsk}
	default: // single file, multiple: no folders of their own to drop
		return []Action{ActParent, ActHere, ActAsk}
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
	case ActParent:
		return i18n.M("Create parent folder")
	case ActHere:
		return i18n.M("Extract here")
	case ActNoFolders:
		return i18n.M("No folders")
	case ActParentOnly:
		return i18n.M("Only create parent folder")
	case ActTopOnly:
		return i18n.M("Only keep top folder")
	case ActAsk:
		return i18n.M("Ask every time")
	}
	return string(a)
}

// ActionDesc is the English description (translate with i18n.T) of an action for a shape.
func ActionDesc(s Shape, a Action) string {
	switch a {
	case ActParent:
		return i18n.M("Put the content into a new folder named after the archive")
	case ActHere:
		switch s {
		case ShapeNested:
			return i18n.M("Keep the nested folders as they are")
		case ShapeSingleDir:
			return i18n.M("Keep the content folder as it is")
		}
		return i18n.M("Put the content straight into the destination")
	case ActNoFolders:
		return i18n.M("Drop the content folders; their items go straight into the destination")
	case ActParentOnly:
		return i18n.M("New folder named after the archive; the nested folders are dropped")
	case ActTopOnly:
		return i18n.M("Keep the top folder only; the inner nested folders are dropped")
	case ActAsk:
		return i18n.M("Show the content tree every time and choose which levels to keep")
	}
	return ""
}

// ShapeSample is a sample content of an archive x.zip for a shape
// (not translated), used in hints and examples.
func ShapeSample(s Shape) string {
	switch s {
	case ShapeSingleFile:
		return "file.txt"
	case ShapeSingleDir:
		return "A/{…}"
	case ShapeNested:
		return "A/B/…/{…}"
	default:
		return "{a, b, C/}"
	}
}

// ActionResult is what ShapeSample(s) of x.zip becomes in the destination
// with action a (not translated); "" for ActAsk.
func ActionResult(s Shape, a Action) string {
	type k struct {
		s Shape
		a Action
	}
	return map[k]string{
		{ShapeSingleFile, ActParent}:   "x/file.txt",
		{ShapeSingleFile, ActHere}:     "file.txt",
		{ShapeSingleDir, ActParent}:    "x/A/{…}",
		{ShapeSingleDir, ActHere}:      "A/{…}",
		{ShapeSingleDir, ActNoFolders}: "{…}",
		{ShapeNested, ActParent}:       "x/A/B/…/{…}",
		{ShapeNested, ActHere}:         "A/B/…/{…}",
		{ShapeNested, ActNoFolders}:    "{…}",
		{ShapeNested, ActParentOnly}:   "x/{…}",
		{ShapeNested, ActTopOnly}:      "A/{…}",
		{ShapeMultiple, ActParent}:     "x/{a, b, C/}",
		{ShapeMultiple, ActHere}:       "{a, b, C/}",
	}[k{s, a}]
}

// DefaultAction is the smart choice used by RuleDefault.
func DefaultAction(s Shape) Action {
	switch s {
	case ShapeSingleFile:
		return ActHere
	case ShapeSingleDir:
		return ActHere
	case ShapeNested:
		return ActTopOnly
	default:
		return ActParent
	}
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
		return &c.SingleFile
	case ShapeSingleDir:
		return &c.SingleDir
	case ShapeNested:
		return &c.Nested
	default:
		return &c.Multiple
	}
}
