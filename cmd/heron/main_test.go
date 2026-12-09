package main

import (
	"bytes"
	"os"
	"path/filepath"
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
func TestAdoptionDecisions(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()
	_, _ = w.WriteString("\nyes\n\na\nf\n")
	w.Close()
	for _, tt := range []struct{ prediction, want string }{{"adopt OK", ""}, {"adopt OK (auto-updates)", "--adopt"}, {"unknown", ""}, {"version mismatch", "--adopt"}, {"unknown", "--force"}} {
		if got := adoptionAction(tt.prediction); got != tt.want {
			t.Errorf("%s: %s", tt.prediction, got)
		}
	}
}

func TestCaptureDryRunDoesNotWrite(t *testing.T) {
	home, config, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HERON_CONFIG_DIR", config)
	t.Setenv("HERON_STATE_DIR", state)
	if err := os.MkdirAll(filepath.Join(home, ".config", "zed"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "zed", "settings.json"), []byte(`{"theme":"dark","apiKey":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cmd, err := root()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"capture", "--dry-run", "zed"})
	if err = cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "theme = \"dark\"") || strings.Contains(out.String(), "secret") {
		t.Fatal(out.String())
	}
	if _, err = os.Stat(filepath.Join(config, "settings")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote settings")
	}
}
