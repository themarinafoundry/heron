package main

import (
	"bytes"
	"github.com/themarinafoundry/heron/internal/config"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

type restoreCommandRunner struct {
	calls   []string
	running bool
}

func (r *restoreCommandRunner) Run(name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if name == "brew" {
		return []byte("zed\n"), nil
	}
	if name == "lsappinfo" && r.running {
		return []byte("pid = 123"), nil
	}
	return nil, nil
}
func (*restoreCommandRunner) Interactive(string, ...string) error { return nil }
func commandFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestRestoreCommandDryRunAndMissingSnapshots(t *testing.T) {
	home, conf, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	local := filepath.Join(home, ".config/zed/settings.json")
	commandFile(t, local, `{"theme":"old"}`)
	commandFile(t, filepath.Join(conf, "settings/zed/home/.config/zed/settings.json"), `{"theme":"new"}`)
	fake := &restoreCommandRunner{}
	old := runner
	runner = fake
	t.Cleanup(func() { runner = old })
	cmd := &cobra.Command{Use: "heron"}
	settingsCommands(cmd, config.Paths{Config: conf, State: state})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"restore", "--dry-run"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "touch ~/.config/zed/settings.json") || strings.Contains(out.String(), "rex-app:") {
		t.Fatal(out.String())
	}
	b, _ := os.ReadFile(local)
	if string(b) != `{"theme":"old"}` {
		t.Fatal(string(b))
	}
	if _, err := os.Stat(state + "/backups"); !os.IsNotExist(err) {
		t.Fatal("backup created")
	}
	if strings.Join(fake.calls, ", ") != "brew list --cask, brew list --formula" {
		t.Fatal(fake.calls)
	}
}
func TestRestoreCommandRunningApp(t *testing.T) {
	home, conf, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	local := filepath.Join(home, ".config/rex/init.lua")
	commandFile(t, local, "old")
	commandFile(t, filepath.Join(conf, "settings/rex-app/home/.config/rex/init.lua"), "new")
	fake := &restoreCommandRunner{running: true}
	old := runner
	runner = fake
	t.Cleanup(func() { runner = old })
	cmd := &cobra.Command{Use: "heron"}
	settingsCommands(cmd, config.Paths{Config: conf, State: state})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"restore", "--yes", "rex-app"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "is running; quit it") {
		t.Fatalf("%v %s", err, out.String())
	}
	b, _ := os.ReadFile(local)
	if string(b) != "old" {
		t.Fatal(string(b))
	}
	if _, err := os.Stat(state + "/backups"); !os.IsNotExist(err) {
		t.Fatal("backup created")
	}
}

func TestRestoreDryRunRunningAndSkipUninstalled(t *testing.T) {
	home, conf, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	commandFile(t, filepath.Join(home, ".config/rex/init.lua"), "old")
	commandFile(t, filepath.Join(conf, "settings/rex-app/home/.config/rex/init.lua"), "new")
	fake := &restoreCommandRunner{running: true}
	old := runner
	runner = fake
	oldRoots := settingsAppRoots
	settingsAppRoots = []string{}
	t.Cleanup(func() { runner = old; settingsAppRoots = oldRoots })
	cmd := &cobra.Command{Use: "heron"}
	settingsCommands(cmd, config.Paths{Config: conf, State: state})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"restore", "--dry-run", "rex-app"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "note: rex-app is running; quit it before restoring") || !strings.Contains(out.String(), "touch ~/.config/rex/init.lua") {
		t.Fatal(out.String())
	}
	cmd = &cobra.Command{Use: "heron"}
	settingsCommands(cmd, config.Paths{Config: conf, State: state})
	out.Reset()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"restore", "--dry-run"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "rex-app: not installed, skipped") {
		t.Fatal(out.String())
	}
}
