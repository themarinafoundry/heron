package main

import (
	"io"
	"os"
	"strings"

	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
)

func homeData(p config.Paths, bin string) (tui.HomeData, error) {
	exe, err := os.Executable()
	if err != nil {
		return tui.HomeData{}, err
	}
	engine, err := syncengine.New(p, runner, io.Discard, strings.NewReader(""))
	if err != nil {
		return tui.HomeData{}, err
	}
	return tui.HomeData{
		Exe: exe,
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
			return append(es, found.Unmanaged...), err
		},
		ProfileApps: func(name string) ([]manifest.Entry, error) {
			if name == engine.Profile() {
				return manifest.Read(p.Manifest(), true)
			}
			apps, _, err := engine.ProfileLists(name, "")
			if err != nil {
				return nil, err
			}
			return manifest.Parse(strings.NewReader(strings.Join(apps, "\n")), "profile "+name)
		},
		Add: func(profile string, e manifest.Entry) error {
			if profile != engine.Profile() {
				return engine.EditProfileApps(profile, []string{manifest.Format(e)}, nil)
			}
			if err := manifest.Add(p.Manifest(), e); err != nil {
				return err
			}
			return engine.AutoSync("add")
		},
		Remove: func(profile string, e manifest.Entry) error {
			if profile != engine.Profile() {
				return engine.EditProfileApps(profile, nil, []string{manifest.Format(e)})
			}
			if err := manifest.Remove(p.Manifest(), e.Name, e.Kind); err != nil {
				return err
			}
			return engine.AutoSync("remove")
		},
	}, nil
}
