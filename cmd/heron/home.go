package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/settings"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
	"github.com/themarinafoundry/heron/recipes"
)

// settingsKind marks main-screen rows that are saved settings only, for something no
// app line installs, such as Zsh, which comes with macOS.
const settingsKind = "settings"

func settingsEntry(id string) manifest.Entry { return manifest.Entry{Kind: settingsKind, Name: id} }

// folderSettingsOnly lists settings saved in the configuration folder (the active
// profile) that no line of heron.txt covers.
func folderSettingsOnly(p config.Paths, apps []manifest.Entry) []manifest.Entry {
	covered := map[string]bool{}
	for _, a := range apps {
		covered[strings.ToLower(filepath.Base(a.Name))] = true
	}
	dirs, _ := os.ReadDir(filepath.Join(p.Config, "settings"))
	var ids []string
	for _, d := range dirs {
		if d.IsDir() && !covered[strings.ToLower(d.Name())] {
			ids = append(ids, d.Name())
		}
	}
	return settingsOnlyIDs(p, ids)
}

// settingsOnlyIDs keeps ids that no app line could install: built-in apps such as Zsh
// and custom settings without a cask. Saved settings of an installable app, such as
// Ghostty, belong to that app's row instead.
func settingsOnlyIDs(p config.Paths, ids []string) []manifest.Entry {
	all, _ := recipes.Load(p.Config)
	installable := map[string]bool{}
	for _, r := range all {
		if !r.System && !r.CustomNoCask {
			installable[strings.ToLower(filepath.Base(r.Cask))] = true
		}
	}
	var out []manifest.Entry
	for _, id := range ids {
		if !installable[strings.ToLower(id)] {
			out = append(out, settingsEntry(id))
		}
	}
	return out
}

// builtInApps are apps that come with macOS and have a settings recipe, such as Zsh.
func builtInApps(p config.Paths) []manifest.Entry {
	all, err := recipes.Load(p.Config)
	if err != nil {
		return nil
	}
	var out []manifest.Entry
	for _, r := range all {
		if r.System {
			out = append(out, settingsEntry(filepath.Base(r.Cask)))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// captureInto saves this Mac's settings for one app into the configuration folder, the
// way heron capture does. A file with a secret can't be decided here, so it says so.
func captureInto(p config.Paths, id string) error {
	all, err := recipes.Load(p.Config)
	if err != nil {
		return err
	}
	for _, r := range all {
		if filepath.Base(r.Cask) != id {
			continue
		}
		e, err := makeSettingsEngine(p)
		if err != nil {
			return err
		}
		snap, warnings, err := e.Snapshot(r)
		if err != nil {
			return err
		}
		if len(warnings) > 0 {
			return fmt.Errorf("%s: %s", id, warnings[0])
		}
		saved := false
		for _, s := range snap.Sections {
			saved = saved || s.Data != nil
		}
		if !saved {
			// Nothing to take from this Mac; never replace saved settings with nothing.
			return fmt.Errorf("%s: this Mac has no %s settings to save", id, r.Name)
		}
		return settings.WriteSnapshot(filepath.Join(p.Config, "settings", id), snap)
	}
	return fmt.Errorf("heron has no settings recipe for %s", id)
}

func homeData(p config.Paths, bin string) (tui.HomeData, error) {
	engine, err := syncengine.New(p, runner, io.Discard, strings.NewReader(""))
	if err != nil {
		return tui.HomeData{}, err
	}
	return tui.HomeData{
		Profiles: func() ([]tui.HomeProfile, string, error) {
			profiles, err := engine.Profiles()
			if err != nil {
				return nil, "", err
			}
			var out []tui.HomeProfile
			for _, pr := range profiles {
				out = append(out, tui.HomeProfile{Name: pr.Name})
			}
			return out, engine.Profile(), nil
		},
		Installed: func() ([]manifest.Entry, error) {
			found, err := discoverInstalled(bin, p.State, io.Discard)
			if err != nil {
				return nil, err
			}
			es, err := manifest.Parse(strings.NewReader(strings.Join(found.Lines, "\n")), "installed apps")
			return append(append(es, found.Unmanaged...), builtInApps(p)...), err
		},
		ProfileApps: func(name string) ([]manifest.Entry, error) {
			if name == engine.Profile() {
				apps, err := manifest.Read(p.Manifest(), true)
				if err != nil {
					return nil, err
				}
				return append(apps, folderSettingsOnly(p, apps)...), nil
			}
			lines, _, err := engine.ProfileLists(name, "")
			if err != nil {
				return nil, err
			}
			apps, err := manifest.Parse(strings.NewReader(strings.Join(lines, "\n")), "profile "+name)
			if err != nil {
				return nil, err
			}
			ids, err := engine.SettingsOnly(name)
			return append(apps, settingsOnlyIDs(p, ids)...), err
		},
		Add: func(profile string, e manifest.Entry) error {
			if e.Kind == settingsKind {
				if profile == engine.Profile() {
					return captureInto(p, e.Name)
				}
				return engine.CopySettings(profile, e.Name)
			}
			if profile != engine.Profile() {
				if err := engine.EditProfileApps(profile, []string{manifest.Format(e)}, nil); err != nil {
					return err
				}
				// The app's saved settings come along, from the profile this Mac uses or another
				// one. The profile this Mac uses gets this Mac's settings when it next pushes.
				err := engine.CopySettings(profile, strings.ToLower(filepath.Base(e.Name)))
				if errors.Is(err, syncengine.ErrNoSavedSettings) {
					return nil
				}
				return err
			}
			return manifest.Add(p.Manifest(), e)
		},
		Remove: func(profile string, e manifest.Entry) error {
			if e.Kind == settingsKind {
				if profile == engine.Profile() {
					// The repository's history keeps the removed settings.
					return os.RemoveAll(filepath.Join(p.Config, "settings", filepath.Base(e.Name)))
				}
				return engine.DropSettings(profile, e.Name)
			}
			if profile != engine.Profile() {
				return engine.EditProfileApps(profile, nil, []string{manifest.Format(e)})
			}
			return manifest.Remove(p.Manifest(), e.Name, e.Kind)
		},
		// One local commit for all the edits, when heron quits; heron sync pushes them.
		Sync: func() error { return engine.SaveLocal("profile apps") },
	}, nil
}
