package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/config"
)

// Marking Zsh on a Mac with no ~/.zshrc must fail, not replace the saved file with nothing.
func TestCaptureIntoRefusesEmptyCapture(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	p := config.Paths{Config: filepath.Join(t.TempDir(), "config"), State: t.TempDir()}
	saved := filepath.Join(p.Config, "settings", "zsh", "home", ".zshrc")
	if err := os.MkdirAll(filepath.Dir(saved), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saved, []byte("antidote load\n"), 0644); err != nil {
		t.Fatal(err)
	}
	err := captureInto(p, "zsh")
	if err == nil || !strings.Contains(err.Error(), "no Zsh settings") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(saved); string(b) != "antidote load\n" {
		t.Fatalf("saved file changed: %q", b)
	}
}
