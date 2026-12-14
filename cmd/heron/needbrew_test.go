package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

// stubBrew makes findBrew report brew at path, or missing when path is "".
func stubBrew(t *testing.T, path string, tty bool) *int {
	t.Helper()
	installs := 0
	oldFind, oldInstall, oldTTY := findBrew, installBrew, interactive
	t.Cleanup(func() { findBrew, installBrew, interactive = oldFind, oldInstall, oldTTY })
	findBrew = func() (string, error) {
		if path == "" {
			return "", errors.New("no brew")
		}
		return path, nil
	}
	installBrew = func() (string, error) { installs++; path = "/opt/homebrew/bin/brew"; return path, nil }
	interactive = func() bool { return tty }
	return &installs
}

func runHeron(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("HERON_CONFIG_DIR", t.TempDir())
	t.Setenv("HERON_STATE_DIR", t.TempDir())
	if stdin != "" {
		r, w, _ := os.Pipe()
		_, _ = w.WriteString(stdin)
		w.Close()
		old := os.Stdin
		os.Stdin = r
		t.Cleanup(func() { os.Stdin = old; r.Close() })
	}
	cmd, err := root()
	if err != nil {
		t.Fatal(err)
	}
	hideCommands(cmd)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err = cmd.Execute()
	return out.String(), err
}

func TestNoBrewOffersInstall(t *testing.T) {
	installs := stubBrew(t, "", true)
	out, err := runHeron(t, "y\n")
	if err != nil || *installs != 1 || !strings.Contains(out, "heron scout") {
		t.Fatal(err, *installs, out)
	}
	// Installed now: the next run doesn't ask again.
	if _, err = runHeron(t, ""); err != nil || *installs != 1 {
		t.Fatal(err, *installs)
	}
}

func TestNoBrewDeclined(t *testing.T) {
	installs := stubBrew(t, "", true)
	if _, err := runHeron(t, "n\n", "push"); !errors.Is(err, errNoBrew) || *installs != 0 {
		t.Fatal(err, *installs)
	}
}

func TestNoBrewNotInteractive(t *testing.T) {
	installs := stubBrew(t, "", false)
	if _, err := runHeron(t, "", "land", "x"); !errors.Is(err, errNoBrew) || *installs != 0 {
		t.Fatal(err, *installs)
	}
	// help still runs without Homebrew.
	if out, err := runHeron(t, "", "help", "land"); err != nil || !strings.Contains(out, "land") {
		t.Fatal(err, out)
	}
}

func TestImportOldOrder(t *testing.T) {
	stubBrew(t, "/opt/homebrew/bin/brew", false)
	file := t.TempDir() + "/heron.json"
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := runHeron(t, "", "import", file, "vm")
	if err == nil || !strings.Contains(err.Error(), "heron import vm "+file) {
		t.Fatal(err)
	}
}
