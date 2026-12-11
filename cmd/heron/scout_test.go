package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Marking Zsh on a Mac with no ~/.zshrc must fail, not replace the saved file with nothing.
func TestCaptureIntoRefusesEmptyCapture(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	saved := filepath.Join(dir, "settings", "zsh", "home", ".zshrc")
	if err := os.MkdirAll(filepath.Dir(saved), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saved, []byte("antidote load\n"), 0644); err != nil {
		t.Fatal(err)
	}
	err := captureInto(dir, "zsh")
	if err == nil || !strings.Contains(err.Error(), "no Zsh settings") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(saved); string(b) != "antidote load\n" {
		t.Fatalf("saved file changed: %q", b)
	}
}

// Adding Zsh writes this Mac's file into the profile even when it already has one, and the
// difference shows first.
func TestCaptureIntoReplacesProfileSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("alias g=git\n"), 0644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	saved := filepath.Join(dir, "settings", "zsh", "home", ".zshrc")
	os.MkdirAll(filepath.Dir(saved), 0755)
	os.WriteFile(saved, []byte("alias g=git status\n"), 0644)
	r, err := recipeFor(dir, "zsh")
	if err != nil {
		t.Fatal(err)
	}
	se, err := makeSettingsEngine(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(settingsDiffer(se, dir, r), "\n")
	if !strings.Contains(got, "~ ~/.zshrc") || !strings.Contains(got, "- alias g=git status") || !strings.Contains(got, "+ alias g=git") {
		t.Fatal(got)
	}
	if err = captureInto(dir, "zsh"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(saved); string(b) != "alias g=git\n" {
		t.Fatalf("saved %q", b)
	}
	if got := settingsDiffer(se, dir, r); len(got) != 0 {
		t.Fatal(got)
	}
}
