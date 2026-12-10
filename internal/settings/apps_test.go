package settings

import (
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type appsRunner struct {
	output string
	calls  []string
}

func (r *appsRunner) Run(n string, a ...string) ([]byte, error) {
	r.calls = append(r.calls, n+" "+strings.Join(a, " "))
	if n == "lsappinfo" {
		return []byte(r.output), nil
	}
	return []byte("zed\n"), nil
}
func (*appsRunner) Interactive(string, ...string) error { return nil }
func TestRunningAndInstalled(t *testing.T) {
	root := t.TempDir()
	runner := &appsRunner{output: "pid = 123"}
	e := &Engine{Home: t.TempDir(), Runner: runner, AppRoots: []string{root}}
	r := recipes.Recipe{Cask: "zed", BundleID: "dev.zed.Zed"}
	if got, err := e.Running(r); err != nil || !got {
		t.Fatalf("running %v %v", got, err)
	}
	runner.output = ""
	if got, err := e.Running(r); err != nil || got {
		t.Fatalf("running %v %v", got, err)
	}
	if err := e.LoadInstalled("brew"); err != nil || !e.Installed(r) {
		t.Fatal("cask not detected", err)
	}
	app := filepath.Join(root, "Example.app", "Contents")
	if err := os.MkdirAll(app, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte(`<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>example.app</string></dict></plist>`), 0600); err != nil {
		t.Fatal(err)
	}
	if !e.Installed(recipes.Recipe{Cask: "other", BundleID: "example.app"}) {
		t.Fatal("bundle not detected")
	}
}

type listRunner map[string]string

func (r listRunner) Run(n string, a ...string) ([]byte, error) {
	return []byte(r[strings.Join(a, " ")]), nil
}
func (listRunner) Interactive(string, ...string) error { return nil }

func TestInstalledFormulaAndSystem(t *testing.T) {
	e := &Engine{Home: t.TempDir(), Runner: listRunner{"list --cask": "zed\n", "list --formula": "antidote\ngo\n"}, AppRoots: []string{}}
	if err := e.LoadInstalled("brew"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		r    recipes.Recipe
		want bool
	}{
		{recipes.Recipe{Cask: "antidote", Formula: "antidote"}, true},
		{recipes.Recipe{Cask: "starship", Formula: "starship"}, false},
		{recipes.Recipe{Cask: "go"}, false}, // a formula of the same name is not the cask
		{recipes.Recipe{Cask: "zed", Formula: "zed"}, false},
		{recipes.Recipe{Cask: "zsh", System: true}, true},
	}
	for _, c := range cases {
		if got := e.Installed(c.r); got != c.want {
			t.Errorf("%s: installed = %v, want %v", c.r.Cask, got, c.want)
		}
	}
}
