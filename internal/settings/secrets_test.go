package settings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/recipes"
)

const zshrc = "export PATH=$HOME/bin:$PATH\nexport ANTHROPIC_API_KEY=sk-ant-api03-abcdefghijklmnopqrstuvwxyz\nalias ll='ls -l'\n"

func secretEngine(t *testing.T, home, config string) *Engine {
	t.Helper()
	pol, err := policy.New(home)
	if err != nil {
		t.Fatal(err)
	}
	return &Engine{Home: home, Config: config, Policy: pol, Runner: captureRunner{}}
}

func TestDiscardSecretsCaptureAndRestore(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	r := recipes.Recipe{Cask: "zsh", System: true, Files: []recipes.File{{Path: "~/.zshrc"}}}
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(zshrc), 0600); err != nil {
		t.Fatal(err)
	}
	e := secretEngine(t, home, config)

	secrets, err := e.FileSecrets(r)
	if err != nil || len(secrets) != 1 {
		t.Fatal(secrets, err)
	}
	s := secrets[0]
	if s.Source != "~/.zshrc" || s.Line != 2 || s.Name != "ANTHROPIC_API_KEY" || s.Rule != "Anthropic key" || s.Masked != "export ANTHROPIC_API_KEY=••••••••" {
		t.Fatalf("%+v", s)
	}
	if err := e.DiscardSecrets(r, []string{s.Source}); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.FileSecrets(r); len(again) != 0 {
		t.Fatalf("asked again: %v", again)
	}

	snap, warnings, err := e.Snapshot(r)
	if err != nil || len(warnings) != 0 {
		t.Fatal(warnings, err)
	}
	dir := filepath.Join(config, "settings", "zsh")
	if err := WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "home/.zshrc"))
	if err != nil {
		t.Fatal(err)
	}
	want := "export PATH=$HOME/bin:$PATH\n# heron: secret left out (ANTHROPIC_API_KEY)\nalias ll='ls -l'\n"
	if string(saved) != want {
		t.Fatalf("saved %q", saved)
	}
	// The user's own file is untouched, and this Mac has nothing to restore.
	if b, _ := os.ReadFile(filepath.Join(home, ".zshrc")); string(b) != zshrc {
		t.Fatalf("local changed: %q", b)
	}
	plan, err := e.PlanRestore(r)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatalf("same Mac: %+v %v", plan.Actions, err)
	}

	// Another Mac with its own key and an older alias: the alias updates, its key stays.
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, ".zshrc"), []byte("export ANTHROPIC_API_KEY=sk-ant-api03-OTHERMACOTHERMACOTHERMAC\nalias ll=ls\n"), 0600); err != nil {
		t.Fatal(err)
	}
	e2 := secretEngine(t, other, config)
	plan, err = e2.PlanRestore(r)
	if err != nil || len(plan.Actions) != 1 {
		t.Fatalf("other Mac: %+v %v", plan.Actions, err)
	}
	if got := string(plan.Actions[0].After); got != "export PATH=$HOME/bin:$PATH\nexport ANTHROPIC_API_KEY=sk-ant-api03-OTHERMACOTHERMACOTHERMAC\nalias ll='ls -l'\n" {
		t.Fatalf("after %q", got)
	}

	// A new Mac without the key keeps the comment, showing where it goes.
	fresh := t.TempDir()
	plan, err = secretEngine(t, fresh, config).PlanRestore(r)
	if err != nil || len(plan.Actions) != 1 || string(plan.Actions[0].After) != want {
		t.Fatalf("fresh Mac: %+v %v", plan.Actions, err)
	}
}

func TestStripSecretsRefusesMultiLineSecret(t *testing.T) {
	pol, _ := policy.New(t.TempDir())
	pem := "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ\n-----END OPENSSH PRIVATE KEY-----\n"
	if blocked, _ := fileBlocked(pol, []byte(pem)); !blocked {
		t.Skip("policy does not flag this sample")
	}
	if _, _, ok := stripSecrets(pol, "~/key", []byte(pem)); ok {
		t.Fatal("a multi-line secret must not be saved")
	}
}
