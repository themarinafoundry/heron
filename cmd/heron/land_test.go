package main

import (
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/status"
)

func TestPickEntries(t *testing.T) {
	es := []manifest.Entry{
		{Kind: "tap", Name: "mongodb/brew"},
		{Kind: "brew", Name: "mongodb/brew/mongodb-community"},
		{Kind: "cask", Name: "ghostty"},
		{Kind: "mas", Name: "497799835", AppName: "Xcode"},
	}
	got, err := pickEntries(es, []string{"Ghostty", "mongodb-community", "xcode", "ghostty"})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range got {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "ghostty,mongodb/brew/mongodb-community,497799835" {
		t.Fatalf("got %v", names)
	}
	// The tap name matches the tap only, not formulae ending in "brew".
	if got, _ := pickEntries(es, []string{"mongodb/brew"}); len(got) != 1 || got[0].Kind != "tap" {
		t.Fatalf("tap: %v", got)
	}
	if _, err := pickEntries(es, []string{"ghostty", "zed", "arc"}); err == nil || !strings.Contains(err.Error(), "zed, arc") {
		t.Fatalf("err %v", err)
	}
}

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
	want := "tap b/new  · tap|cask zed|brew b/new/tool  · tap not trusted yet|vscode golang.go  · not checked; Homebrew skips it if installed"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %q", strings.Join(got, "|"))
	}
}
