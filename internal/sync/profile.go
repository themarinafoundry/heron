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
// each a complete heron file with its own app list and settings, and nowhere else.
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

// Landed is the profile last landed on this Mac with heron land. It is local to the Mac,
// never synced, and only marks that profile in lists.
func (e *Engine) Landed() string {
	b, _ := os.ReadFile(filepath.Join(e.Paths.State, "profile"))
	if name := strings.TrimSpace(string(b)); name != "" && validProfile(name) == nil {
		return name
	}
	return DefaultProfile
}

// SetLanded records the profile heron land applied on this Mac.
func (e *Engine) SetLanded(name string) error {
	if err := os.MkdirAll(e.Paths.State, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.Paths.State, "profile"), []byte(name+"\n"), 0600)
}

// ProfileInfo describes one profile for listing.
type ProfileInfo struct {
	Name   string
	File   string
	Apps   int
	Landed bool // last landed on this Mac
}

// Profiles lists the profiles in the configuration folder.
func (e *Engine) Profiles() ([]ProfileInfo, error) {
	landed := e.Landed()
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
		out = append(out, ProfileInfo{Name: name, File: rel, Apps: countApps(b.Apps), Landed: name == landed})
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
	if err := validProfile(name); err != nil {
		return Bundle{}, err
	}
	data, err := e.readProfileData(profilePath(name))
	if os.IsNotExist(err) {
		return Bundle{}, e.noProfile(name)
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

// noProfile says that a profile doesn't exist and lists the ones that do.
func (e *Engine) noProfile(name string) error {
	profiles, _ := e.Profiles()
	if len(profiles) == 0 {
		return fmt.Errorf("no profile %q, and there are no profiles yet. Make one with heron scout or heron profile create", name)
	}
	var names []string
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	return fmt.Errorf("no profile %q. Profiles: %s", name, strings.Join(names, ", "))
}

// HasProfile reports an error naming the profiles there are when name isn't one of them.
func (e *Engine) HasProfile(name string) error {
	_, err := e.readProfile(name)
	return err
}

// Checkout expands a profile into a new temporary folder laid out as heron.txt,
// machines/, settings/ and app-settings.toml, for the app list and settings code to read and
// edit. A missing profile is empty when allowMissing is set. The caller removes the folder.
func (e *Engine) Checkout(name string, allowMissing bool) (string, error) {
	b, err := e.readProfile(name)
	if err != nil {
		if !allowMissing || validProfile(name) != nil || !e.missing(name) {
			return "", err
		}
		b = Bundle{Heron: FileVersion, Apps: []string{}}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	files, err := b.files(home)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "heron-"+name+"-")
	if err != nil {
		return "", err
	}
	for rel, data := range files {
		if err = writeAtomic(filepath.Join(dir, filepath.FromSlash(rel)), data, 0600); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func (e *Engine) missing(name string) bool {
	_, err := e.readProfileData(profilePath(name))
	return os.IsNotExist(err)
}

// Checkin saves a folder made by Checkout, after edits, as the profile, policy-checked.
func (e *Engine) Checkin(name, dir string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	b, err := e.bundleAt(dir)
	if err != nil {
		return err
	}
	return e.writeProfile(name, b)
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
// With no source the profile starts empty.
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
	src := Bundle{Heron: FileVersion, Apps: []string{}}
	if source != "" {
		var err error
		if src, err = e.readProfile(source); err != nil {
			return err
		}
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
	if err := e.writeProfile(name, b); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "Created profile %s with %d apps and settings for %d (%s)\n", name, countApps(b.Apps), len(b.Settings), profilePath(name))
	return e.SaveLocal("create profile " + name)
}

// DeleteProfile removes a profile file. The default profile can't be deleted.
func (e *Engine) DeleteProfile(name string) error {
	if name == DefaultProfile {
		return fmt.Errorf("the default profile can't be deleted")
	}
	if err := validProfile(name); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(e.Paths.Config, profilePath(name))); err != nil {
		if os.IsNotExist(err) {
			return e.noProfile(name)
		}
		return err
	}
	pruneEmpty(filepath.Join(e.Paths.Config, "profiles"), e.Paths.Config)
	fmt.Fprintf(e.Out, "Deleted profile %s\n", name)
	return e.SaveLocal("delete profile " + name)
}

// inFolder turns a folder into the file <folder>/<profile>.json, so export and import can
// be given just a place: heron export default ~/Desktop.
func inFolder(path, name string) string {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return filepath.Join(path, name+".json")
	}
	return path
}

// ExportProfile writes a profile's file as an export ("-" for standard output). dest may be
// a folder, which gets <profile>.json.
func (e *Engine) ExportProfile(name, dest string) error {
	if dest != "-" {
		dest = inFolder(dest, name)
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

// ImportProfile saves a heron file as profile name. It installs nothing; heron land does.
// src may be a folder holding <profile>.json.
func (e *Engine) ImportProfile(name, src string, yes bool) error {
	if err := validProfile(name); err != nil {
		return err
	}
	src = inFolder(src, name)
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
	fmt.Fprintf(e.Out, "Saved %s as profile %s (%d apps). Install it on this Mac with: heron land %s\n", src, name, countApps(b.Apps), name)
	return e.SaveLocal("import profile " + name)
}
