package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsAddRemove(t *testing.T) {
	home, dir, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HERON_CONFIG_DIR", dir)
	t.Setenv("HERON_STATE_DIR", state)
	run := func(args ...string) error {
		root, err := root()
		if err != nil {
			return err
		}
		root.SetOut(&bytes.Buffer{})
		root.SetErr(&bytes.Buffer{})
		root.SetArgs(args)
		return root.Execute()
	}
	if err := run("settings", "add", "My Tool", "~/one.json"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "app-settings.toml")
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "Open a pull request") {
		t.Fatal(string(b))
	}
	if err := os.WriteFile(path, append(b, []byte("# keep this comment\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("settings", "add", "My Tool", "~/two"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	for _, v := range []string{"# keep this comment", "~/one.json", "~/two"} {
		if !strings.Contains(string(b), v) {
			t.Fatal(string(b))
		}
	}
	if err := run("settings", "remove", "My Tool", "~/one.json"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if strings.Contains(string(b), "~/one.json") {
		t.Fatal(string(b))
	}
	if err := run("settings", "remove", "My Tool"); err != nil {
		t.Fatal(err)
	}
}

type planRunner struct{}

func (*planRunner) Run(_ string, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "info" {
		return []byte(`{"casks":[]}`), nil
	}
	return []byte(""), nil
}
func (*planRunner) Interactive(string, ...string) error { return nil }

func TestInvalidCustomDoesNotBreakPlan(t *testing.T) {
	home, dir, state, bin := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HERON_CONFIG_DIR", dir)
	t.Setenv("HERON_STATE_DIR", state)
	t.Setenv("PATH", bin)
	commandFile(t, filepath.Join(bin, "brew"), "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "brew"), 0755); err != nil {
		t.Fatal(err)
	}
	commandFile(t, filepath.Join(state, "cask-index.json"), "[]")
	commandFile(t, filepath.Join(dir, "heron.txt"), "")
	commandFile(t, filepath.Join(dir, "app-settings.toml"), "[[app]]\nname='bad'\nlocations=['~/.ssh/id_rsa']\n")
	old := runner
	runner = &planRunner{}
	t.Cleanup(func() { runner = old })
	cmd, err := root()
	if err != nil {
		t.Fatal(err)
	}
	cmd.SetArgs([]string{"plan"})
	if err = cmd.Execute(); err != nil {
		t.Fatalf("plan: %v", err)
	}
	cmd, err = root()
	if err != nil {
		t.Fatal(err)
	}
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"settings", "bad"})
	if err = cmd.Execute(); err == nil || !strings.Contains(err.Error(), "blocked by policy") {
		t.Fatalf("settings: %v", err)
	}
}
