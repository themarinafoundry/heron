package sync

import (
	"bytes"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"howett.net/plist"
)

type recordingRunner struct {
	brew.ExecRunner
	calls      [][]string
	bootoutErr error
}

func (r *recordingRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "osascript" || name == "launchctl" {
		r.calls = append(r.calls, append([]string{name}, args...))
		if name == "launchctl" && args[0] == "bootout" {
			return nil, r.bootoutErr
		}
		return nil, nil
	}
	return r.ExecRunner.Run(name, args...)
}

func TestCheckFetchOnlyAndNotifications(t *testing.T) {
	bare, a, _ := setup(t)
	b, out := clone(t, bare)
	runner := &recordingRunner{}
	b.Runner = runner
	head := b.head()
	check := func(want, calls int) {
		t.Helper()
		got, err := b.Check(true)
		if err != nil || got != want || len(runner.calls) != calls {
			t.Fatalf("Check = %d, %v; calls %v", got, err, runner.calls)
		}
		if b.head() != head {
			t.Fatal("Check changed HEAD")
		}
	}
	check(0, 0)
	write(t, a, "machines/one.txt", "cask one\n")
	if err := a.AutoSync("one"); err != nil {
		t.Fatal(err)
	}
	check(1, 1)
	if got := runner.calls[0]; !reflect.DeepEqual(got, []string{"osascript", "-e", "display notification \"1 incoming change(s) — run heron sync review\" with title \"heron\""}) {
		t.Fatal(got)
	}
	check(1, 1)
	write(t, a, "machines/two.txt", "cask two\n")
	if err := a.AutoSync("two"); err != nil {
		t.Fatal(err)
	}
	check(2, 2)
	if !strings.Contains(runner.calls[1][2], "2 incoming") {
		t.Fatal(runner.calls)
	}
	if err := b.save(head); err != nil {
		t.Fatal(err)
	}
	check(2, 2) // saving approval must preserve notification state
	gitTest(t, "-C", b.Paths.Config, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing"))
	out.Reset()
	check(0, 2)
	if !strings.Contains(out.String(), "fetch origin failed") {
		t.Fatal(out.String())
	}
}

func TestCheckUninitialized(t *testing.T) {
	_, e, out := setup(t)
	e.Paths.Config = filepath.Join(t.TempDir(), "missing")
	count, err := e.Check(true)
	if err != nil || count != 0 || out.Len() != 0 {
		t.Fatalf("%d %v %q", count, err, out.String())
	}
}

func TestCheckAcrossProfileMoveDoesNotMigrate(t *testing.T) {
	bare, a, _ := setup(t)
	legacyProfileRepo(t, a)
	gitTest(t, "-C", a.Paths.Config, "push", "-q")
	b, _ := clone(t, bare)
	head := b.head()
	if err := a.AutoSync("migrate"); err != nil {
		t.Fatal(err)
	}
	count, err := b.Check(false)
	if err != nil || count != 1 || b.head() != head {
		t.Fatalf("Check across profile move = %d, %v; HEAD = %s", count, err, b.head())
	}
	if got := tracked(t, b); got != ".gitignore\nheron.json" {
		t.Fatalf("Check migrated the repository:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(b.Paths.Config, "profiles/default.json")); !os.IsNotExist(err) {
		t.Fatalf("Check wrote a profile: %v", err)
	}
}

func TestSchedule(t *testing.T) {
	t.Setenv("HERON_CONFIG_DIR", "/tmp/config with spaces")
	t.Setenv("HERON_STATE_DIR", "/tmp/state")
	dir := t.TempDir()
	binary := filepath.Join(dir, "heron")
	if err := os.WriteFile(binary, nil, 0755); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{bootoutErr: fmt.Errorf("Could not find service")}
	out := new(bytes.Buffer)
	s := &Scheduler{Runner: runner, Out: out, State: filepath.Join(dir, "state"), LaunchAgents: filepath.Join(dir, "agents"), UID: 123, Executable: func() (string, error) { return binary, nil }}
	for _, interval := range []time.Duration{14 * time.Minute, 24*time.Hour + time.Second, time.Hour + time.Nanosecond} {
		if err := s.Install(interval); err == nil {
			t.Fatalf("accepted %s", interval)
		}
	}
	if len(runner.calls) != 0 {
		t.Fatal(runner.calls)
	}
	if err := s.Install(time.Hour); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.path())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("generated plist:\n%s", data)
	var a launchAgent
	if _, err := plist.Unmarshal(data, &a); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(binary)
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "state", "logs", "sync-check.log")
	if a.Label != scheduleLabel || !reflect.DeepEqual(a.ProgramArguments, []string{resolved, "sync", "check", "--notify"}) || a.StartInterval != 3600 || a.RunAtLoad || a.ProcessType != "Background" || !a.LowPriorityIO || a.StandardOutPath != log || a.StandardErrorPath != log {
		t.Fatalf("agent: %+v", a)
	}
	if a.EnvironmentVariables["HERON_CONFIG_DIR"] != "/tmp/config with spaces" || a.EnvironmentVariables["HERON_STATE_DIR"] != "/tmp/state" || a.EnvironmentVariables["PATH"] != schedulePath || a.EnvironmentVariables["HOME"] != os.Getenv("HOME") {
		t.Fatal(a.EnvironmentVariables)
	}
	want := [][]string{{"launchctl", "bootout", "gui/123/dev.heron.sync"}, {"launchctl", "bootstrap", "gui/123", s.path()}}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatal(runner.calls)
	}
	out.Reset()
	if err := s.Status(); err != nil || !strings.Contains(out.String(), "interval: 1h0m0s") || !strings.Contains(out.String(), "last run: never") {
		t.Fatalf("status: %q %v", out.String(), err)
	}
	if err := os.WriteFile(log, []byte("log"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := s.Status(); err != nil || !strings.Contains(out.String(), "last run (log modified):") {
		t.Fatalf("status: %q %v", out.String(), err)
	}
	if err := s.Off(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path()); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(runner.calls[2], want[0]) {
		t.Fatal(runner.calls)
	}
	os.Unsetenv("HERON_CONFIG_DIR")
	os.Unsetenv("HERON_STATE_DIR")
	if err := s.Install(15 * time.Minute); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(s.path())
	a = launchAgent{}
	if _, err := plist.Unmarshal(data, &a); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.EnvironmentVariables["HERON_CONFIG_DIR"]; ok {
		t.Fatal(a.EnvironmentVariables)
	}
	if _, ok := a.EnvironmentVariables["HERON_STATE_DIR"]; ok {
		t.Fatal(a.EnvironmentVariables)
	}
}

func TestStableExecutableUsesBrewLink(t *testing.T) {
	prefix := t.TempDir()
	cellar := filepath.Join(prefix, "Cellar", "heron", "1.0.0", "bin", "heron")
	if err := os.MkdirAll(filepath.Dir(cellar), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(prefix, "bin", "heron")
	if err := os.Symlink(cellar, link); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(cellar) // t.TempDir is under /var, a symlink to /private/var
	want := filepath.Join(real[:strings.Index(real, "/Cellar/")], "bin", "heron")
	if got := stableExecutable(real); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got := stableExecutable("/usr/local/libexec/heron"); got != "/usr/local/libexec/heron" {
		t.Fatal(got)
	}
}
