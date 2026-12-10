package sync

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/themarinafoundry/heron/internal/manifest"
)

// DefaultProfile is the initial profile. All profiles are stored in profiles/<name>.json,
// each a complete heron file with its own app list and settings.
// Each Mac uses one profile at a time; the configuration folder is its expanded copy.
const DefaultProfile = "default"

const defaultProfileFile = "profiles/default.json"
const legacyProfileFile = "heron.json"

func profilePath(name string) string {
	if name == "" || name == DefaultProfile {
		return defaultProfileFile
	}
	return "profiles/" + name + ".json"
}

// isProfileFile reports whether a repository path holds a profile.
func isProfileFile(rel string) bool {
	name, ok := strings.CutPrefix(rel, "profiles/")
	return ok && strings.HasSuffix(name, ".json") && !strings.Contains(name, "/") && safeName.MatchString(strings.TrimSuffix(name, ".json"))
}

func profileName(rel string) string {
	if rel == legacyProfileFile {
		return DefaultProfile
	}
	return strings.TrimSuffix(strings.TrimPrefix(rel, "profiles/"), ".json")
}

func validProfile(name string) error {
	if !safeName.MatchString(name) || strings.ToLower(name) != name {
		return fmt.Errorf("profile names use lowercase letters, digits, dots and dashes: %q", name)
	}
	return nil
}

// Profile is the profile this Mac uses. It is local to the Mac and never synced.
func (e *Engine) Profile() string {
	b, _ := os.ReadFile(filepath.Join(e.Paths.State, "profile"))
	if name := strings.TrimSpace(string(b)); name != "" && validProfile(name) == nil {
		return name
	}
	return DefaultProfile
}

func (e *Engine) setProfile(name string) error {
	if err := os.MkdirAll(e.Paths.State, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.Paths.State, "profile"), []byte(name+"\n"), 0600)
}

// activeFile is the repository file this Mac packs into and unpacks from.
func (e *Engine) activeFile() string { return profilePath(e.Profile()) }

// ProfileInfo describes one profile for listing.
type ProfileInfo struct {
	Name   string
	File   string
	Apps   int
	Active bool
}

// Profiles lists the profiles in the configuration folder, saving the active one first.
func (e *Engine) Profiles() ([]ProfileInfo, error) {
	if err := e.pack(); err != nil {
		return nil, err
	}
	active := e.Profile()
	var out []ProfileInfo
	add := func(rel string) {
		data, err := e.readProfileData(rel)
		if err != nil {
			return
		}
		b, err := decodeBundle(data)
		if err != nil {
			return
		}
		name := profileName(rel)
		out = append(out, ProfileInfo{Name: name, File: rel, Apps: countApps(b.Apps), Active: name == active})
	}
	add(defaultProfileFile)
	matches, _ := filepath.Glob(filepath.Join(e.Paths.Config, "profiles", "*.json"))
	sort.Strings(matches)
	for _, m := range matches {
		if rel := "profiles/" + filepath.Base(m); isProfileFile(rel) && rel != defaultProfileFile {
			add(rel)
		}
	}
	return out, nil
}

func (e *Engine) readProfile(name string) (Bundle, error) {
	data, err := e.readProfileData(profilePath(name))
	if os.IsNotExist(err) {
		return Bundle{}, fmt.Errorf("no profile %q; heron profile lists them", name)
	}
	if err != nil {
		return Bundle{}, err
	}
	if _, err = e.expand(data); err != nil {
		return Bundle{}, fmt.Errorf("profile %s: %w", name, err)
	}
	return decodeBundle(data)
}

// readProfileData also reads the default profile before its repository path is migrated.
func (e *Engine) readProfileData(file string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(e.Paths.Config, file))
	if os.IsNotExist(err) && file == defaultProfileFile {
		return os.ReadFile(filepath.Join(e.Paths.Config, legacyProfileFile))
	}
	return data, err
}

func (e *Engine) writeProfile(name string, b Bundle) error {
	b.Exported = ""
	data, err := encodeBundle(b)
	if err != nil {
		return err
	}
	if _, err = e.expand(data); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(e.Paths.Config, profilePath(name)), data, 0644)
}

// ProfileApp is an app a new profile can include: a line of the app list, or settings
// for something no line installs (such as Zsh).
type ProfileApp struct {
	Line string // app list line, empty for settings-only entries
	ID   string // settings id, if the app has captured settings
}

func (a ProfileApp) String() string {
	if a.Line == "" {
		return "settings only: " + a.ID
	}
	if a.ID != "" {
		return a.Line + "   (with settings)"
	}
	return a.Line
}

// settingsID is the settings folder name for an app list line ("cask stablyai/orca/orca" -> "orca").
func settingsID(line string) string {
	x, err := manifest.ParseLine(line)
	if err != nil || x.Name == "" {
		return ""
	}
	return strings.ToLower(filepath.Base(x.Name))
}

// ProfileChoices lists what a new profile made from source can include.
func (e *Engine) ProfileChoices(source string) ([]ProfileApp, error) {
	if source == e.Profile() {
		if err := e.pack(); err != nil {
			return nil, err
		}
	}
	b, err := e.readProfile(source)
	if err != nil {
		return nil, err
	}
	var out []ProfileApp
	used := map[string]bool{}
	for _, l := range b.Apps {
		if s := strings.TrimSpace(l); s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		a := ProfileApp{Line: l}
		if id := settingsID(l); id != "" {
			if _, ok := b.Settings[id]; ok {
				a.ID = id
				used[id] = true
			}
		}
		out = append(out, a)
	}
	var rest []string
	for id := range b.Settings {
		if !used[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	for _, id := range rest {
		out = append(out, ProfileApp{ID: id})
	}
	return out, nil
}

// CreateProfile writes a new profile with the chosen apps of source and their settings.
func (e *Engine) CreateProfile(name, source string, picked []ProfileApp) error {
	if err := validProfile(name); err != nil {
		return err
	}
	if name == DefaultProfile {
		return fmt.Errorf("%q is the profile in %s; pick another name", DefaultProfile, defaultProfileFile)
	}
	if _, err := os.Stat(filepath.Join(e.Paths.Config, profilePath(name))); err == nil {
		return fmt.Errorf("profile %s already exists", name)
	}
	src, err := e.readProfile(source)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	b := Bundle{Heron: FileVersion, Apps: []string{}, Machines: src.Machines, CustomApps: src.CustomApps}
	for _, a := range picked {
		if a.Line != "" {
			b.Apps = append(b.Apps, a.Line)
		}
		if a.ID != "" {
			keep[a.ID] = true
		}
	}
	for id, entries := range src.Settings {
		if keep[id] {
			if b.Settings == nil {
				b.Settings = map[string][]BundleEntry{}
			}
			b.Settings[id] = entries
		}
	}
	for id, l := range src.Exclude {
		if keep[id] {
			if b.Exclude == nil {
				b.Exclude = map[string][]string{}
			}
			b.Exclude[id] = l
		}
	}
	if err = e.writeProfile(name, b); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "Created profile %s with %d apps and settings for %d (%s)\n", name, countApps(b.Apps), len(b.Settings), profilePath(name))
	return e.AutoSync("create profile " + name)
}

// UseProfile switches this Mac to another profile: it saves the current one, then
// rebuilds the configuration folder from the new one, backing up what it replaces.
func (e *Engine) UseProfile(name string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	current := e.Profile()
	if name == current {
		fmt.Fprintf(e.Out, "Already using profile %s\n", name)
		return nil
	}
	if _, err := e.readProfile(name); err != nil {
		return err
	}
	if err := e.AutoSync("profile " + current); err != nil {
		return err
	}
	if err := e.pack(); err != nil {
		return err
	}
	if err := e.setProfile(name); err != nil {
		return err
	}
	if err := e.unpack("profile"); err != nil {
		_ = e.setProfile(current)
		return err
	}
	fmt.Fprintf(e.Out, "This Mac now uses profile %s. Next: heron land, then heron restore\n", name)
	return nil
}

// ProfileLists returns a profile's app list and the machine list it keeps for machine,
// as heron.txt lines. The profile this Mac uses is current in the folder, so callers read
// that one from there instead.
func (e *Engine) ProfileLists(name, machine string) (apps, local []string, err error) {
	if err := validProfile(name); err != nil {
		return nil, nil, err
	}
	b, err := e.readProfile(name)
	if err != nil {
		return nil, nil, err
	}
	return b.Apps, b.Machines[machine], nil
}

// DeleteProfile removes a profile file. The default and active profiles can't be deleted.
func (e *Engine) DeleteProfile(name string) error {
	switch {
	case name == DefaultProfile:
		return fmt.Errorf("the default profile can't be deleted")
	case name == e.Profile():
		return fmt.Errorf("this Mac uses profile %s; switch first with heron profile use", name)
	}
	if err := validProfile(name); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(e.Paths.Config, profilePath(name))); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("no profile %q", name)
		}
		return err
	}
	pruneEmpty(filepath.Join(e.Paths.Config, "profiles"), e.Paths.Config)
	fmt.Fprintf(e.Out, "Deleted profile %s\n", name)
	return e.AutoSync("delete profile " + name)
}

// ExportProfile writes another profile's file as an export ("-" for standard output).
func (e *Engine) ExportProfile(name, dest string) error {
	if name == "" || name == e.Profile() {
		return e.Export(dest)
	}
	b, err := e.readProfile(name)
	if err != nil {
		return err
	}
	b.Exported = time.Now().UTC().Format(time.RFC3339)
	data, err := encodeBundle(b)
	if err != nil {
		return err
	}
	if dest == "-" {
		_, err = e.Out.Write(data)
		return err
	}
	if err = writeAtomic(dest, data, 0600); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "Exported profile %s (%d apps) to %s\n", name, countApps(b.Apps), dest)
	return nil
}

// ImportProfile saves a heron file as a profile other than the one this Mac uses.
func (e *Engine) ImportProfile(src, name string, yes bool) error {
	if name == "" || name == e.Profile() {
		return e.Import(src, yes)
	}
	if err := validProfile(name); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	b, err := decodeBundle(data)
	if err != nil {
		return fmt.Errorf("%s is not a heron file: %w", src, err)
	}
	if _, err = e.expand(data); err != nil {
		return err
	}
	path := filepath.Join(e.Paths.Config, profilePath(name))
	if old, err := os.ReadFile(path); err == nil {
		b.Exported = ""
		if fresh, _ := encodeBundle(b); bytes.Equal(old, fresh) {
			fmt.Fprintln(e.Out, "Already up to date.")
			return nil
		}
		if !yes && !e.confirm(fmt.Sprintf("Replace profile %s with %s? y/N ", name, src)) {
			fmt.Fprintln(e.Out, "Nothing changed.")
			return nil
		}
	}
	if err = e.writeProfile(name, b); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "Saved %s as profile %s (%d apps). Use it on this Mac with: heron profile use %s\n", src, name, countApps(b.Apps), name)
	return e.AutoSync("import profile " + name)
}
