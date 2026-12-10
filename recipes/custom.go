package recipes

import (
	"fmt"
	"github.com/themarinafoundry/heron/internal/policy"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

const CustomHeader = "# Apps whose settings heron syncs, in addition to the built-in apps.\n# Want an app built in for everyone? Open a pull request with a recipe (see CONTRIBUTING.md).\n# Otherwise list where its settings live below and heron will sync them.\n"

type CustomApp struct {
	Name      string   `toml:"name" json:"name"`
	Cask      string   `toml:"cask" json:"cask,omitempty"`
	BundleID  string   `toml:"bundle_id" json:"bundle_id,omitempty"`
	QuitFirst bool     `toml:"quit_first" json:"quit_first,omitempty"`
	Locations []string `toml:"locations" json:"locations"`
}
type customDocument struct {
	Apps []CustomApp `toml:"app"`
}

var slugChars = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(slugChars.ReplaceAllString(strings.ToLower(s), "-"), "-")
}
func ParseCustom(data []byte, home string) ([]CustomApp, error) {
	var doc customDocument
	md, err := toml.Decode(string(data), &doc)
	if err != nil {
		return nil, err
	}
	if f := md.Undecoded(); len(f) > 0 {
		return nil, fmt.Errorf("unknown app-settings fields: %v", f)
	}
	pol, err := policy.New(home)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, a := range doc.Apps {
		if strings.TrimSpace(a.Name) == "" || len(a.Locations) == 0 {
			return nil, fmt.Errorf("app %q: name and locations are required", a.Name)
		}
		if slug(a.Name) == "" {
			return nil, fmt.Errorf("app %q: name must contain a letter or digit", a.Name)
		}
		n := strings.ToLower(a.Name)
		if names[n] {
			return nil, fmt.Errorf("duplicate app name %q", a.Name)
		}
		names[n] = true
		if a.Cask != "" && (a.Cask == "." || a.Cask == ".." || strings.ContainsAny(a.Cask, `\`)) {
			return nil, fmt.Errorf("app %q: invalid cask", a.Name)
		}
		for _, loc := range a.Locations {
			invalid := !strings.HasPrefix(loc, "~/") || strings.ContainsAny(loc, "*?[]{}\\")
			for _, part := range strings.Split(loc, "/") {
				if part == ".." {
					invalid = true
				}
			}
			if invalid || filepath.Clean(loc) == "~" {
				return nil, fmt.Errorf("app %q location %q: must be a home-relative path without .. or globs", a.Name, loc)
			}
			if pol.NeverRead(loc) {
				return nil, fmt.Errorf("app %q location %q: blocked by policy", a.Name, loc)
			}
		}
	}
	return doc.Apps, nil
}
func ReadCustom(config, home string) ([]CustomApp, error) {
	b, err := os.ReadFile(filepath.Join(config, "app-settings.toml"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	apps, err := ParseCustom(b, home)
	if err != nil {
		return nil, fmt.Errorf("app-settings.toml: %w", err)
	}
	return apps, nil
}
func locationKey(s string) string { return filepath.Clean(s) }
func Load(config string) ([]Recipe, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	apps, err := ReadCustom(config, home)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, r := range all {
		ids[strings.ToLower(filepath.Base(r.Cask))] = true
	}
	for _, a := range apps {
		index := -1
		if a.Cask != "" {
			for i, r := range all {
				if strings.EqualFold(filepath.Base(r.Cask), filepath.Base(a.Cask)) {
					index = i
					break
				}
			}
		}
		if index < 0 {
			id := a.Cask
			if id == "" {
				id = slug(a.Name)
			}
			if ids[strings.ToLower(filepath.Base(id))] {
				return nil, fmt.Errorf("app %q: duplicate settings id %q", a.Name, id)
			}
			ids[strings.ToLower(filepath.Base(id))] = true
			all = append(all, Recipe{Schema: 1, Name: a.Name, Cask: id, BundleID: a.BundleID, QuitFirst: a.QuitFirst, Status: "custom", CustomNoCask: a.Cask == ""})
			index = len(all) - 1
		}
		r := &all[index]
		group := a
		group.Locations = nil
		seen := map[string]bool{}
		for _, f := range r.Files {
			seen[locationKey(f.Path)] = true
		}
		for _, j := range r.JSON {
			seen[locationKey(j.Path)] = true
		}
		for _, d := range r.Defaults {
			seen[locationKey("~/Library/Preferences/"+d.Domain+".plist")] = true
		}
		for _, loc := range a.Locations {
			key := locationKey(loc)
			if seen[key] {
				continue
			}
			seen[key] = true
			r.CustomLocations = append(r.CustomLocations, loc)
			group.Locations = append(group.Locations, loc)
			path := filepath.Join(home, strings.TrimPrefix(loc, "~/"))
			info, statErr := os.Stat(path)
			switch {
			case strings.HasPrefix(key, "~/Library/Preferences/") && filepath.Dir(key) == "~/Library/Preferences" && strings.HasSuffix(key, ".plist"):
				r.Defaults = append(r.Defaults, Defaults{Domain: strings.TrimSuffix(filepath.Base(key), ".plist"), Include: []string{"*"}})
			case strings.HasSuffix(loc, "/") || (statErr == nil && info.IsDir()):
				r.Files = append(r.Files, File{Path: loc})
			case strings.EqualFold(filepath.Ext(loc), ".json") || strings.EqualFold(filepath.Ext(loc), ".jsonc"):
				r.JSON = append(r.JSON, JSON{Path: loc, Include: []string{"*"}})
			default:
				r.Files = append(r.Files, File{Path: loc})
			}
		}
		r.CustomGroups = append(r.CustomGroups, group)
	}
	return all, nil
}

// EncodeCustom emits one app table, suitable for replacing a table in the original document.
// Optional fields are written only when set, and each location gets its own line.
func EncodeCustom(a CustomApp) (string, error) {
	var b strings.Builder
	b.WriteString("[[app]]\n")
	fmt.Fprintf(&b, "name       = %s\n", tomlString(a.Name))
	if a.Cask != "" {
		fmt.Fprintf(&b, "cask       = %s\n", tomlString(a.Cask))
	}
	if a.BundleID != "" {
		fmt.Fprintf(&b, "bundle_id  = %s\n", tomlString(a.BundleID))
	}
	if a.QuitFirst {
		b.WriteString("quit_first = true\n")
	}
	b.WriteString("locations  = [\n")
	for _, loc := range a.Locations {
		fmt.Fprintf(&b, "  %s,\n", tomlString(loc))
	}
	b.WriteString("]\n")
	return b.String(), nil
}

// tomlString quotes s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// HomeRelative turns a path the shell already expanded (/Users/me/x) back into ~/x.
// Paths outside home are returned unchanged so validation can reject them.
func HomeRelative(home, loc string) string {
	if !filepath.IsAbs(loc) {
		return loc
	}
	rel, err := filepath.Rel(home, loc)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return loc
	}
	out := "~/" + filepath.ToSlash(rel)
	if strings.HasSuffix(loc, "/") {
		out += "/"
	}
	return out
}
