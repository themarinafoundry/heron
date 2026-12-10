package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
)

func TestSyncPaneCLICompatibilityAndCapture(t *testing.T) {
	dir := t.TempDir()
	p := config.Paths{Config: filepath.Join(dir, "config"), State: filepath.Join(dir, "state")}
	t.Setenv("HOME", dir)
	t.Setenv("HERON_CONFIG_DIR", p.Config)
	t.Setenv("HERON_STATE_DIR", p.State)
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Test")
	t.Setenv("GIT_CONFIG_KEY_1", "user.email")
	t.Setenv("GIT_CONFIG_VALUE_1", "test@example.invalid")
	previous := runner
	runner = brew.ExecRunner{}
	defer func() { runner = previous }()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	remote := filepath.Join(dir, "remote.git")
	git("init", "--bare", "--initial-branch=main", remote)
	e, err := syncengine.New(p, runner, &bytes.Buffer{}, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Init("", remote, ""); err != nil {
		t.Fatal(err)
	}
	before := git("-C", p.Config, "rev-parse", "HEAD")
	if err = os.WriteFile(p.Manifest(), []byte("brew local\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERON_SYNC_PANE_CAPTURE", "1")
	cmd, err := root()
	if err != nil {
		t.Fatal(err)
	}
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs([]string{"capture", "zed"})
	if err = cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if git("-C", p.Config, "rev-parse", "HEAD") != before {
		t.Fatal("pane capture committed or pushed before explicit Push")
	}
	t.Setenv("HERON_SYNC_PANE_CAPTURE", "")
	for _, command := range []string{"sync", "fly"} {
		cmd, err = root()
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		cmd.SetIn(strings.NewReader(""))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{command})
		if err = cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "Local commits not pushed:") || strings.Contains(out.String(), "only on this Mac") {
			t.Fatal(out.String())
		}
	}
	if git("--git-dir", remote, "rev-parse", "main") == before {
		t.Fatal("nonterminal sync did not retain Status push behavior")
	}
	cmd, err = root()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"init", "review", "status", "check", "schedule"} {
		found, _, err := cmd.Find([]string{"fly", name})
		if err != nil || found.Name() != name {
			t.Fatalf("missing subcommand %s: %v", name, err)
		}
	}
	if syncTerminal(&bytes.Buffer{}) {
		t.Fatal("buffer is a terminal")
	}
}
