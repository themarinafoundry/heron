package sync

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/themarinafoundry/heron/internal/manifest"
)

// EditProfileApps changes an inactive profile's app list, preserving its order,
// comments, settings and other data. Inputs are manifest lines; identity is kind/name.
// The active profile must be edited through heron.txt. It only writes the profile file;
// call AutoSync to commit and push, once after a batch of edits.
func (e *Engine) EditProfileApps(name string, add, remove []string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	if name == e.Profile() {
		return fmt.Errorf("edit the active profile through heron.txt")
	}
	identity := func(line string) (string, error) {
		es, err := manifest.Parse(strings.NewReader(line), "profile "+name)
		if err != nil {
			return "", err
		}
		if len(es) != 1 {
			return "", fmt.Errorf("expected one app line: %q", line)
		}
		return es[0].Kind + ":" + es[0].Name, nil
	}
	drops := map[string]bool{}
	for _, line := range remove {
		key, err := identity(line)
		if err != nil {
			return err
		}
		drops[key] = true
	}
	keys := make([]string, len(add))
	for i, line := range add {
		key, err := identity(line)
		if err != nil {
			return err
		}
		keys[i] = key
	}
	b, err := e.readProfile(name)
	if err != nil {
		return err
	}
	kept := make([]string, 0, len(b.Apps)+len(add))
	seen := map[string]bool{}
	for _, line := range b.Apps {
		key, err := identity(line)
		if err != nil {
			// Blank lines and comments are part of the profile's formatting.
			if s := strings.TrimSpace(line); s != "" && !strings.HasPrefix(s, "#") {
				return err
			}
			kept = append(kept, line)
			continue
		}
		if !drops[key] && !seen[key] {
			kept = append(kept, line)
			seen[key] = true
		}
	}
	for i, line := range add {
		if !seen[keys[i]] {
			kept = append(kept, line)
			seen[keys[i]] = true
		}
	}
	b.Apps = kept
	return e.writeProfile(name, b)
}

// SettingsOnly lists the settings a profile carries for things no app line installs,
// such as Zsh, which comes with macOS.
func (e *Engine) SettingsOnly(name string) ([]string, error) {
	if name == e.Profile() {
		if err := e.pack(); err != nil {
			return nil, err
		}
	}
	b, err := e.readProfile(name)
	if err != nil {
		return nil, err
	}
	covered := map[string]bool{}
	for _, l := range b.Apps {
		if id := settingsID(l); id != "" {
			covered[id] = true
		}
	}
	var out []string
	for id := range b.Settings {
		if !covered[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}

// CopySettings copies one app's saved settings (and its exclusions) into an inactive
// profile, from the profile this Mac uses or else the first other profile that has them.
func (e *Engine) CopySettings(to, id string) error {
	if err := validProfile(to); err != nil {
		return err
	}
	if to == e.Profile() {
		return fmt.Errorf("capture settings into the active profile instead")
	}
	if err := e.pack(); err != nil {
		return err
	}
	if dst, err := e.readProfile(to); err != nil {
		return err
	} else if _, ok := dst.Settings[id]; ok {
		return nil // keep what the profile already has
	}
	sources := []string{e.Profile()}
	infos, err := e.Profiles()
	if err != nil {
		return err
	}
	for _, p := range infos {
		if p.Name != e.Profile() && p.Name != to {
			sources = append(sources, p.Name)
		}
	}
	for _, from := range sources {
		src, err := e.readProfile(from)
		if err != nil {
			return err
		}
		entries, ok := src.Settings[id]
		if !ok {
			continue
		}
		dst, err := e.readProfile(to)
		if err != nil {
			return err
		}
		if dst.Settings == nil {
			dst.Settings = map[string][]BundleEntry{}
		}
		dst.Settings[id] = entries
		if ex, ok := src.Exclude[id]; ok {
			if dst.Exclude == nil {
				dst.Exclude = map[string][]string{}
			}
			dst.Exclude[id] = ex
		}
		return e.writeProfile(to, dst)
	}
	return fmt.Errorf("%w for %s yet; capture them on a Mac that uses it", ErrNoSavedSettings, id)
}

// ErrNoSavedSettings means no profile has settings saved for an app.
var ErrNoSavedSettings = errors.New("no profile has saved settings")

// DropSettings removes one app's saved settings from an inactive profile.
func (e *Engine) DropSettings(name, id string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	if name == e.Profile() {
		return fmt.Errorf("remove settings from the active profile's folder instead")
	}
	b, err := e.readProfile(name)
	if err != nil {
		return err
	}
	delete(b.Settings, id)
	delete(b.Exclude, id)
	return e.writeProfile(name, b)
}
