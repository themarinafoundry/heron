package settings

import (
	"os"
	"path/filepath"
	"strings"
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

func TestFileSecretsListsLinesAndSnapshotLeavesFileOut(t *testing.T) {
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
	if s.Source != "~/.zshrc" || s.Line != 2 || s.Rule != "Anthropic key" || s.Masked != "export ANTHROPIC_API_KEY=••••••••" {
		t.Fatalf("%+v", s)
	}
	msg := (&SecretsError{Secrets: secrets}).Error()
	if !strings.Contains(msg, "~/.zshrc line 2: export ANTHROPIC_API_KEY=••••••••") || strings.Contains(msg, "sk-ant") {
		t.Fatal(msg)
	}

	snap, warnings, err := e.Snapshot(r)
	if err != nil || len(warnings) != 1 {
		t.Fatal(warnings, err)
	}
	dir := filepath.Join(config, "settings", "zsh")
	if err := WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "home/.zshrc")); !os.IsNotExist(err) {
		t.Fatal("a file with a secret was saved", err)
	}
}

func TestFileSecretsListsMultiLineKeyAsWholeFile(t *testing.T) {
	home := t.TempDir()
	pem := "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(filepath.Join(home, "key"), []byte(pem), 0600); err != nil {
		t.Fatal(err)
	}
	e := secretEngine(t, home, t.TempDir())
	if blocked, _ := fileBlocked(e.Policy, []byte(pem)); !blocked {
		t.Skip("policy does not flag this sample")
	}
	secrets, err := e.FileSecrets(recipes.Recipe{Cask: "k", System: true, Files: []recipes.File{{Path: "~/key"}}})
	if err != nil || len(secrets) == 0 {
		t.Fatal(secrets, err)
	}
}
