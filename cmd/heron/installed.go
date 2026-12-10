package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"github.com/themarinafoundry/heron/recipes"
)

// installedDiscovery preserves import's lines, source labels, and warnings. Unmanaged
// apps are display-only: no valid manifest line can install them without an ID or cask.
type installedDiscovery struct {
	Lines, Sources []string
	Unmanaged      []manifest.Entry
}

func discoverInstalled(bin, state string, warnings io.Writer) (installedDiscovery, error) {
	out, e := runner.Run(bin, "bundle", "dump", "--file=-")
	if e != nil {
		return installedDiscovery{}, e
	}
	lines, sources, e := parseBrewfile(out, warnings)
	if e != nil {
		return installedDiscovery{}, e
	}

	apps, e := scan.Apps(runner, bin, state)
	if e != nil {
		return installedDiscovery{}, e
	}
	var unmanaged []manifest.Entry
	known := map[string]bool{}
	for _, line := range lines {
		x, err := manifest.ParseLine(line)
		if err == nil {
			known[x.Kind+":"+x.Name] = true
		}
	}
	for _, app := range apps {
		if app.MAS {
			fmt.Fprintf(warnings, "App Store suggestion (find its numeric ID): %s\n", app.Path)
			unmanaged = append(unmanaged, manifest.Entry{Kind: "app", Name: app.Path, AppName: "App Store app"})
			continue
		}
		if app.Cask == nil {
			fmt.Fprintf(warnings, "No cask match: %s\n", app.Path)
			unmanaged = append(unmanaged, manifest.Entry{Kind: "app", Name: app.Path, AppName: "no cask match"})
			continue
		}
		x := manifest.Entry{Kind: "cask", Name: app.Cask.Token}
		if known[x.Kind+":"+x.Name] {
			continue
		}

		x.Settings, e = recipes.Match(x.Kind, x.Name)
		if e != nil {
			return installedDiscovery{}, e
		}
		lines = append(lines, manifest.Format(x))
		sources = append(sources, "found in "+app.Path)
		known[x.Kind+":"+x.Name] = true
	}
	return installedDiscovery{Lines: lines, Sources: sources, Unmanaged: unmanaged}, nil
}

// managedInstalledEntries deliberately excludes apps merely found in /Applications.
func managedInstalledEntries(bin string) ([]manifest.Entry, error) {
	var es []manifest.Entry
	for _, kind := range []string{"brew", "cask"} {
		flag := "--formula"
		if kind == "cask" {
			flag = "--cask"
		}
		out, err := runner.Run(bin, "list", flag)
		if err != nil {
			return nil, err
		}
		for _, name := range strings.Fields(string(out)) {
			es = append(es, manifest.Entry{Kind: kind, Name: name})
		}
	}
	return es, nil
}
