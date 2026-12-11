package main

import (
	"bytes"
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

// settingsKind marks scout rows that are saved settings only, for something no app line
// installs, such as Zsh, which comes with macOS.
const settingsKind = "settings"

func settingsEntry(id string) manifest.Entry { return manifest.Entry{Kind: settingsKind, Name: id} }

// errNoRecipe and errNothingToSave let adding an app go ahead without settings.
var (
	errNoRecipe      = errors.New("no settings recipe")
	errNothingToSave = errors.New("nothing to save")
)

// settingsOnly lists settings saved in an expanded profile that no app line covers.
func settingsOnly(dir string, apps []manifest.Entry) []manifest.Entry {
	covered := map[string]bool{}
	for _, a := range apps {
		covered[tui.SettingsID(a)] = true
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "settings"))
	var ids []string
	for _, d := range entries {
		if d.IsDir() && !covered[strings.ToLower(d.Name())] {
			ids = append(ids, d.Name())
		}
	}
	return settingsOnlyIDs(dir, ids)
}

// settingsOnlyIDs keeps ids that no app line could install: built-in apps such as Zsh
// and custom settings without a cask. Saved settings of an installable app, such as
// Ghostty, belong to that app's row instead.
func settingsOnlyIDs(dir string, ids []string) []manifest.Entry {
	all, _ := recipes.Load(dir)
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
func builtInApps(dir string) []manifest.Entry {
	all, err := recipes.Load(dir)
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

// recipeFor finds the settings recipe for a settings id in an expanded profile.
func recipeFor(dir, id string) (recipes.Recipe, error) {
	all, err := recipes.Load(dir)
	if err != nil {
		return recipes.Recipe{}, err
	}
	for _, r := range all {
		if strings.EqualFold(filepath.Base(r.Cask), id) {
			return r, nil
		}
	}
	return recipes.Recipe{}, fmt.Errorf("%s: %w", id, errNoRecipe)
}

// captureInto saves this Mac's settings for one app into an expanded profile, replacing
// what the profile had. A file with a secret stops it with an error.
func captureInto(dir, id string) error {
	r, err := recipeFor(dir, id)
	if err != nil {
		return err
	}
	e, err := makeSettingsEngine(dir)
	if err != nil {
		return err
	}
	if secrets, err := e.FileSecrets(r); err != nil {
		return err
	} else if len(secrets) > 0 {
		return &settings.SecretsError{Secrets: secrets}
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
		return fmt.Errorf("%s: this Mac has no %s settings to save: %w", id, r.Name, errNothingToSave)
	}
	return settings.WriteSnapshot(filepath.Join(dir, "settings", id), snap)
}

// settingsDiffer lists what saving this Mac's settings into the expanded profile would
// change: + only on this Mac, - only in the profile, ~ different. Nil when they match or
// the app isn't on this Mac.
func settingsDiffer(se *settings.Engine, dir string, r recipes.Recipe) []string {
	id := filepath.Base(r.Cask)
	snap, warnings, err := se.Snapshot(r)
	if err != nil || !snap.Installed {
		return nil
	}
	if len(warnings) > 0 {
		return []string{"! " + warnings[0]}
	}
	saved := filepath.Join(dir, "settings", id)
	writes, removes, err := settings.SnapshotChanges(saved, snap)
	if err != nil {
		return []string{"! " + err.Error()}
	}
	data := map[string][]byte{}
	for _, s := range snap.Sections {
		data[s.Path] = s.Data
	}
	var out []string
	for _, w := range writes {
		rel := "settings/" + id + "/" + filepath.ToSlash(w)
		old, err := os.ReadFile(filepath.Join(saved, w))
		if os.IsNotExist(err) {
			out = append(out, "+ "+syncengine.Location(rel))
			continue
		}
		if bytes.Equal(old, data[w]) {
			continue
		}
		out = append(out, "~ "+syncengine.Location(rel))
		for _, l := range syncengine.DescribeFile(rel, old, data[w]) {
			out = append(out, "    "+l)
		}
	}
	for _, rm := range removes {
		out = append(out, "- "+syncengine.Location("settings/"+id+"/"+filepath.ToSlash(rm)))
	}
	return out
}

func homeData(p config.Paths, bin string) (tui.HomeData, error) {
	engine, err := syncengine.New(p, runner, os.Stderr, strings.NewReader(""))
	if err != nil {
		return tui.HomeData{}, err
	}
	engine.Out = io.Discard
	// edit expands a profile, changes it and saves it back to its file.
	edit := func(name string, fn func(dir string) error) error {
		dir, err := engine.Checkout(name, true)
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err = fn(dir); err != nil {
			return err
		}
		return engine.Checkin(name, dir)
	}
	read := func(name string, fn func(dir string) error) error {
		dir, err := engine.Checkout(name, true)
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		return fn(dir)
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
			return out, engine.Landed(), nil
		},
		Installed: func() ([]manifest.Entry, error) {
			found, err := discoverInstalled(bin, p.State, io.Discard)
			if err != nil {
				return nil, err
			}
			es, err := manifest.Parse(strings.NewReader(strings.Join(found.Lines, "\n")), "installed apps")
			return append(append(es, found.Unmanaged...), builtInApps(p.Config)...), err
		},
		ProfileApps: func(name string) (apps []manifest.Entry, err error) {
			err = read(name, func(dir string) error {
				if apps, err = manifest.Read(filepath.Join(dir, "heron.txt"), true); err != nil {
					return err
				}
				apps = append(apps, settingsOnly(dir, apps)...)
				return nil
			})
			return apps, err
		},
		Differs: func(name string) (map[string][]string, error) {
			out := map[string][]string{}
			err := read(name, func(dir string) error {
				all, err := recipes.Load(dir)
				if err != nil {
					return err
				}
				se, err := makeSettingsEngine(dir)
				if err != nil {
					return err
				}
				_ = se.LoadInstalled(bin)
				for _, r := range all {
					if lines := settingsDiffer(se, dir, r); len(lines) > 0 {
						out[filepath.Base(r.Cask)] = lines
					}
				}
				return nil
			})
			return out, err
		},
		Add: func(profile string, e manifest.Entry) error {
			return edit(profile, func(dir string) error {
				if e.Kind != settingsKind {
					if err := manifest.Add(filepath.Join(dir, "heron.txt"), e); err != nil {
						return err
					}
				}
				err := captureInto(dir, tui.SettingsID(e))
				if e.Kind != settingsKind && (errors.Is(err, errNoRecipe) || errors.Is(err, errNothingToSave)) {
					return nil // an app without settings to save
				}
				return err
			})
		},
		Update: func(profile string, e manifest.Entry) error {
			return edit(profile, func(dir string) error { return captureInto(dir, tui.SettingsID(e)) })
		},
		Remove: func(profile string, e manifest.Entry) error {
			return edit(profile, func(dir string) error {
				if e.Kind != settingsKind {
					if err := manifest.Remove(filepath.Join(dir, "heron.txt"), e.Name, e.Kind); err != nil {
						return err
					}
				}
				// The repository's history keeps the removed settings.
				return os.RemoveAll(filepath.Join(dir, "settings", tui.SettingsID(e)))
			})
		},
		// One local commit for all the edits, when scout quits; heron push sends them.
		Sync: func() error { return engine.SaveLocal("scout") },
	}, nil
}
