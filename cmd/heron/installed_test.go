package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
)

type installedRunner struct{ calls []string }

func (r *installedRunner) Run(bin string, args ...string) ([]byte, error) {
	key := strings.Join(args, " ")
	r.calls = append(r.calls, key)
	switch key {
	case "bundle dump --file=-":
		return []byte("tap \"homebrew/cask\"\nbrew \"jq\"\ncask \"zed\"\nflatpak \"unsupported\"\n"), nil
	case "info --cask --installed --json=v2":
		return []byte(`{"casks":[]}`), nil
	case "list --formula":
		return []byte("jq\n"), nil
	case "list --cask":
		return []byte("zed\n"), nil
	}
	return nil, fmt.Errorf("unavailable: %s %s", bin, key)
}
func (r *installedRunner) Interactive(bin string, args ...string) error {
	r.calls = append(r.calls, strings.Join(args, " "))
	return nil
}
func TestDiscoverInstalledPreservesImport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	state := t.TempDir()
	commandFile(t, filepath.Join(state, "cask-index.json"), "[]")
	fake := &installedRunner{}
	old := runner
	runner = fake
	t.Cleanup(func() { runner = old })
	var warnings bytes.Buffer
	got, err := discoverInstalled("brew", state, &warnings)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Lines, []string{"tap homebrew/cask", "brew jq", "cask zed +settings"}) {
		t.Fatal(got.Lines)
	}
	if !reflect.DeepEqual(got.Sources, []string{"Brewfile dump", "Brewfile dump", "Brewfile dump"}) {
		t.Fatal(got.Sources)
	}
	if !strings.Contains(warnings.String(), "Skipping unsupported Brewfile line: flatpak") {
		t.Fatal(warnings.String())
	}
}
func TestHomeDataWithoutConfigAndInactiveEditing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := config.Paths{Config: filepath.Join(t.TempDir(), "config"), State: t.TempDir()}
	data, err := homeData(p, "brew")
	if err != nil {
		t.Fatal(err)
	}
	profiles, active, err := data.Profiles()
	if err != nil || active != "default" || len(profiles) != 1 || profiles[0].Name != "default" {
		t.Fatal(profiles, active, err)
	}
	if es, err := data.ProfileApps("default"); err != nil || len(es) != 0 {
		t.Fatal(es, err)
	}
	app := manifest.Entry{Kind: "cask", Name: "zed", Settings: true}
	if err := data.Add("default", app); err != nil {
		t.Fatal(err)
	}
	es, err := manifest.Read(p.Manifest(), false)
	if err != nil || len(es) != 1 || !reflect.DeepEqual(es[0], app) {
		t.Fatal(es, err)
	}
	commandFile(t, filepath.Join(p.Config, "profiles/vm.json"), `{"heron":1,"apps":["brew jq"]}`)
	if err := data.Add("vm", app); err != nil {
		t.Fatal(err)
	}
	if err := data.Remove("vm", manifest.Entry{Kind: "brew", Name: "jq"}); err != nil {
		t.Fatal(err)
	}
	es, err = data.ProfileApps("vm")
	if err != nil || !reflect.DeepEqual(es, []manifest.Entry{app}) {
		t.Fatal(es, err)
	}
	if err := data.Remove("default", app); err != nil {
		t.Fatal(err)
	}
}
func TestUninstallInstalledOutsideManifest(t *testing.T) {
	// brew.Find must resolve an executable; the fake runner handles every invocation.
	bin := t.TempDir()
	commandFile(t, filepath.Join(bin, "brew"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(bin, "brew"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	fake := &installedRunner{}
	old := runner
	runner = fake
	t.Cleanup(func() { runner = old })
	p := config.Paths{Config: filepath.Join(t.TempDir(), "config"), State: t.TempDir()}
	run := func(args ...string) error {
		cmd := &cobra.Command{Use: "heron"}
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		uninstallCommand(cmd, p)
		cmd.SetArgs(args)
		return cmd.Execute()
	}
	if err := run("uninstall", "--keep", "--yes", "zed"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(fake.calls, "|"), "uninstall --cask zed") {
		t.Fatal(fake.calls)
	}
	fake.calls = nil
	if err := run("uninstall", "--keep", "--yes", "unmanaged-app"); err == nil {
		t.Fatal("accepted unmanaged app")
	}
	for _, call := range fake.calls {
		if strings.HasPrefix(call, "uninstall") {
			t.Fatal("uninstalled unknown app", fake.calls)
		}
	}
	// A negative response to the existing y/N prompt must not uninstall.
	input, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldIn; input.Close() })
	writer.WriteString("n\n")
	writer.Close()
	fake.calls = nil
	if err := run("uninstall", "--keep", "zed"); err != nil {
		t.Fatal(err)
	}
	for _, call := range fake.calls {
		if strings.HasPrefix(call, "uninstall") {
			t.Fatal("declined uninstall ran", fake.calls)
		}
	}
}
