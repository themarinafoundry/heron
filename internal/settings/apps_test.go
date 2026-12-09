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
