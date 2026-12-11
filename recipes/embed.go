package recipes

import (
	"embed"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

//go:embed *.toml
var files embed.FS

type File struct {
	Path     string   `toml:"path"`
	Optional bool     `toml:"optional"`
	Include  []string `toml:"include"`
	Exclude  []string `toml:"exclude"`
	// StripComments saves a shell file without its # comment lines, for generated files
	// such as ~/.p10k.zsh whose comments are documentation full of example values.
	StripComments bool `toml:"strip_comments"`
}
type Guard struct {
	Key    string `toml:"key"`
	Equals any    `toml:"equals"`
}
type JSON struct {
	Path    string   `toml:"path"`
	Include []string `toml:"include"`
	Exclude []string `toml:"exclude"`
	Guard   Guard    `toml:"guard"`
}
type Defaults struct {
	Domain  string   `toml:"domain"`
	Include []string `toml:"include"`
	Exclude []string `toml:"exclude"`
}
type SQLite struct {
	Path    string   `toml:"path"`
	Table   string   `toml:"table"`
	Where   string   `toml:"where"`
	Columns []string `toml:"columns"`
}
type Extensions struct {
	List string `toml:"list"`
	Kind string `toml:"kind"`
}
type VersionedDir struct {
	Glob string `toml:"glob"`
	Pick string `toml:"pick"`
}
type Recipe struct {
	CustomLocations []string     `toml:"-"`
	CustomGroups    []CustomApp  `toml:"-"`
	CustomNoCask    bool         `toml:"-"`
	Schema          int          `toml:"schema"`
	Name            string       `toml:"name"`
	Cask            string       `toml:"cask"`    // also the recipe's id; filled from formula or name when unset
	Formula         string       `toml:"formula"` // Homebrew formula, for command-line tools
	System          bool         `toml:"system"`  // ships with macOS, so always installed
	BundleID        string       `toml:"bundle_id"`
	Status          string       `toml:"status"`
	QuitFirst       bool         `toml:"quit_first"`
	Tap             string       `toml:"tap"`
	VerifiedOn      string       `toml:"verified_on"`
	Docs            []string     `toml:"docs"`
	Note            string       `toml:"note"`
	Files           []File       `toml:"file"`
	JSON            []JSON       `toml:"json"`
	Defaults        []Defaults   `toml:"defaults"`
	SQLite          []SQLite     `toml:"sqlite"`
	Extensions      []Extensions `toml:"extensions"`
	VersionedDir    VersionedDir `toml:"versioned_dir"`
	Never           struct {
		Items []string `toml:"items"`
	} `toml:"never"`
}

// Parse rejects unrecognised fields so a misspelled safety rule cannot be ignored.
func Parse(data []byte) (Recipe, error) {
	var r Recipe
	md, err := toml.Decode(string(data), &r)
	if err != nil {
		return r, err
	}
	if fields := md.Undecoded(); len(fields) != 0 {
		return r, fmt.Errorf("unknown recipe fields: %v", fields)
	}
	set := 0
	for _, ok := range []bool{r.Cask != "", r.Formula != "", r.System} {
		if ok {
			set++
		}
	}
	if r.Schema != 1 || r.Name == "" || set != 1 {
		return r, fmt.Errorf("recipe needs schema 1, a name and exactly one of cask, formula or system")
	}
	switch {
	case r.Formula != "":
		r.Cask = r.Formula
	case r.System:
		r.Cask = slug(r.Name)
	}
	if r.Status != "verified" && r.Status != "documented" && r.Status != "experimental" {
		return r, fmt.Errorf("invalid recipe status %q", r.Status)
	}
	for _, j := range r.JSON {
		if len(j.Include) == 0 {
			return r, fmt.Errorf("json %s: include is required", j.Path)
		}
	}
	for _, d := range r.Defaults {
		if len(d.Include) == 0 {
			return r, fmt.Errorf("defaults %s: include is required", d.Domain)
		}
	}
	for _, s := range r.SQLite {
		if len(s.Columns) == 0 {
			return r, fmt.Errorf("sqlite %s: columns are required", s.Path)
		}
	}
	validate := func(patterns []string) error {
		for _, pattern := range patterns {
			if _, err := filepath.Match(pattern, "probe"); err != nil {
				return fmt.Errorf("invalid glob %q: %w", pattern, err)
			}
		}
		return nil
	}
	if r.VersionedDir.Glob != "" {
		if r.VersionedDir.Pick != "newest" {
			return r, fmt.Errorf("unsupported versioned directory selection %q", r.VersionedDir.Pick)
		}
		if err := validate([]string{r.VersionedDir.Glob}); err != nil {
			return r, err
		}
	}
	for _, f := range r.Files {
		if err := validate(append(append([]string{}, f.Include...), f.Exclude...)); err != nil {
			return r, err
		}
	}
	for _, j := range r.JSON {
		if err := validate(append(append([]string{}, j.Include...), j.Exclude...)); err != nil {
			return r, err
		}
	}
	for _, d := range r.Defaults {
		if err := validate(append(append([]string{}, d.Include...), d.Exclude...)); err != nil {
			return r, err
		}
	}
	return r, nil
}
func All() ([]Recipe, error) {
	entries, err := files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var out []Recipe
	for _, entry := range entries {
		b, err := files.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		r, err := Parse(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		out = append(out, r)
	}
	return out, nil
}

// Kind is the heron.txt kind that installs the app: "cask", "brew", or "" when nothing does.
func (r Recipe) Kind() string {
	switch {
	case r.Formula != "":
		return "brew"
	case r.System || r.CustomNoCask:
		return ""
	}
	return "cask"
}

// Covers reports whether a heron.txt entry installs the app this recipe describes.
func (r Recipe) Covers(kind, name string) bool {
	return kind != "" && kind == r.Kind() && strings.EqualFold(filepath.Base(r.Cask), filepath.Base(name))
}

// Match reports whether a built-in recipe covers a heron.txt entry.
func Match(kind, token string) (bool, error) {
	all, err := All()
	if err != nil {
		return false, err
	}
	for _, r := range all {
		if r.Covers(kind, token) {
			return true, nil
		}
	}
	return false, nil
}
