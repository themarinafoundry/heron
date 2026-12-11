package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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

func commandFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestScoutEditsProfileFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := config.Paths{Config: filepath.Join(t.TempDir(), "config"), State: t.TempDir()}
	data, err := homeData(p, "brew")
	if err != nil {
		t.Fatal(err)
	}
	profiles, landed, err := data.Profiles()
	if err != nil || landed != "default" || len(profiles) != 0 {
		t.Fatal(profiles, landed, err)
	}
	if es, err := data.ProfileApps("default"); err != nil || len(es) != 0 {
		t.Fatal(es, err)
	}
	app := manifest.Entry{Kind: "cask", Name: "zed", Settings: true}
	if err := data.Add("default", app); err != nil {
		t.Fatal(err)
	}
	if es, err := data.ProfileApps("default"); err != nil || !reflect.DeepEqual(es, []manifest.Entry{app}) {
		t.Fatal(es, err)
	}
	for _, gone := range []string{"heron.txt", "settings"} {
		if _, err := os.Stat(filepath.Join(p.Config, gone)); !os.IsNotExist(err) {
			t.Fatal(gone, "written outside the profile file")
		}
	}
	commandFile(t, filepath.Join(p.Config, "profiles/vm.json"), `{"heron":1,"apps":["brew jq"],"settings":{"jq":[{"kind":"file","path":"~/.jq","content":"def x: 1;\\n"}]}}`)
	if err := data.Add("vm", app); err != nil {
		t.Fatal(err)
	}
	if err := data.Remove("vm", manifest.Entry{Kind: "brew", Name: "jq"}); err != nil {
		t.Fatal(err)
	}
	es, err := data.ProfileApps("vm")
	if err != nil || !reflect.DeepEqual(es, []manifest.Entry{app}) {
		t.Fatal(es, err)
	}
	b, _ := os.ReadFile(filepath.Join(p.Config, "profiles/vm.json"))
	if strings.Contains(string(b), "jq") {
		t.Fatalf("removing jq left its settings: %s", b)
	}
	// Zsh comes with macOS: adding it needs this Mac's settings.
	if err := data.Add("vm", settingsEntry("zsh")); err == nil || !strings.Contains(err.Error(), "no Zsh settings") {
		t.Fatal(err)
	}
}
