package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestParseBrewfile(t *testing.T) {
	b, err := os.ReadFile("../../internal/testhelper/testdata/dump")
	if err != nil {
		t.Fatal(err)
	}
	var warnings bytes.Buffer
	lines, sources, err := parseBrewfile(b, &warnings)
	if err != nil || len(lines) != 3 || len(sources) != 3 {
		t.Fatal(lines, sources, err)
	}
	if lines[2] != "cask stablyai/orca/orca +settings" || !strings.Contains(warnings.String(), "flatpak") {
		t.Fatal(lines, warnings.String())
	}
}

func TestPlainHeronPrintsCommands(t *testing.T) {
	stubBrew(t, "/opt/homebrew/bin/brew", false)
	t.Setenv("HERON_CONFIG_DIR", t.TempDir())
	t.Setenv("HERON_STATE_DIR", t.TempDir())
	cmd, err := root()
	if err != nil {
		t.Fatal(err)
	}
	hideCommands(cmd)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(nil)
	if err = cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"heron scout", "heron land <profile>", "push", "pull"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(want, out.String())
		}
	}
	if strings.Contains(out.String(), "doctor") {
		t.Fatal("hidden command shown", out.String())
	}
}
