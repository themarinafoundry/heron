package main

import (
	"io"

	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"path/filepath"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/status"
)

func TestToInstall(t *testing.T) {
	items := []status.Item{
		{Entry: manifest.Entry{Kind: "tap", Name: "a/tapped"}, Status: "trusted"},
		{Entry: manifest.Entry{Kind: "tap", Name: "b/new"}, Status: "trusted, not tapped yet"},
		{Entry: manifest.Entry{Kind: "cask", Name: "ghostty"}, Status: "installed"},
		{Entry: manifest.Entry{Kind: "cask", Name: "zed"}, Status: "missing"},
		{Entry: manifest.Entry{Kind: "brew", Name: "b/new/tool"}, Status: "blocked (tap not trusted)"},
		{Entry: manifest.Entry{Kind: "vscode", Name: "golang.go"}, Status: "unknown"},
	}
	var got []string
	for _, c := range toInstall(items) {
		got = append(got, c.String())
	}
	want := "+ cask zed  install|+ brew b/new/tool  install · tap not trusted yet|+ vscode golang.go  install · not checked; Homebrew skips it if installed"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %q", strings.Join(got, "|"))
	}
}

func TestToUninstall(t *testing.T) {
	dump := []byte("tap \"themarinafoundry/tap\"\nbrew \"jq\"\nbrew \"themarinafoundry/tap/heron\"\ncask \"zed\"\ncask \"orca\"\nbrew \"redis\", restart_service: :changed\n")
	es := []manifest.Entry{{Kind: "brew", Name: "jq"}, {Kind: "cask", Name: "stablyai/orca/orca"}, {Kind: "npm", Name: "@openai/codex"}}
	dump = append(dump, "brew \"node\"\n"...) // installed for the npm package: kept
	steps, err := toUninstall(dump, es)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range steps {
		got = append(got, s.String())
	}
	want := "- cask zed  uninstall · not in the profile|- brew redis  uninstall · not in the profile"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %q", strings.Join(got, "|"))
	}
}

func TestLandNeedsAProfileName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := config.Paths{Config: t.TempDir(), State: t.TempDir()}
	e, err := syncengine.New(p, runner, io.Discard, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err := landArgs(e, nil); err == nil || !strings.Contains(err.Error(), "no profiles yet") {
		t.Fatal(err)
	}
	commandFile(t, filepath.Join(p.Config, "profiles/vm.json"), `{"heron":1,"apps":["brew jq"]}`)
	commandFile(t, filepath.Join(p.Config, "profiles/default.json"), `{"heron":1,"apps":[]}`)
	if err := landArgs(e, nil); err == nil || !strings.Contains(err.Error(), "Profiles: default, vm") {
		t.Fatal(err)
	}
	if err := landArgs(e, []string{"work"}); err == nil || !strings.Contains(err.Error(), `no profile "work". Profiles: default, vm`) {
		t.Fatal(err)
	}
	if err := landArgs(e, []string{"vm"}); err != nil {
		t.Fatal(err)
	}
}

func TestEntriesAtReadsThisMacsList(t *testing.T) {
	p := config.Paths{Config: t.TempDir(), State: t.TempDir()}
	dir := t.TempDir()
	commandFile(t, filepath.Join(dir, "heron.txt"), "cask zed\nbrew work-tool @work\n")
	commandFile(t, filepath.Join(dir, "machines", filepath.Base(p.Machine())), "brew htop\n")
	commandFile(t, filepath.Join(dir, "machines", "other-mac.txt"), "brew btop\n")
	es, err := entriesAt(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range es {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "zed,htop" {
		t.Fatal(names)
	}
}
