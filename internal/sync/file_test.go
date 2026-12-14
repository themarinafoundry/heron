package sync

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
)

func fileEngine(t *testing.T, answer string) (*Engine, *bytes.Buffer) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	d := t.TempDir()
	out := &bytes.Buffer{}
	// No Git repository here, so AutoSync is a no-op.
	e, err := New(config.Paths{Config: filepath.Join(d, "config"), State: filepath.Join(d, "state")}, brew.ExecRunner{}, out, strings.NewReader(answer))
	if err != nil {
		t.Fatal(err)
	}
	return e, out
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportRefusesUnsafeFiles(t *testing.T) {
	for name, body := range map[string]string{
		"outside home":  `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"~/../../etc/hosts","content":""}]}}`,
		"absolute":      `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"/etc/hosts","content":""}]}}`,
		"never read":    `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"~/.ssh/config","content":"Host *\n"}]}}`,
		"secret":        `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"~/.zshrc","content":"export GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789\n"}]}}`,
		"bad app name":  `{"heron":1,"apps":[],"settings":{"../x":[{"kind":"file","path":"~/.zshrc","content":""}]}}`,
		"bad domain":    `{"heron":1,"apps":[],"settings":{"x":[{"kind":"defaults","domain":"../evil","content":""}]}}`,
		"unknown kind":  `{"heron":1,"apps":[],"settings":{"x":[{"kind":"script","path":"~/a","content":""}]}}`,
		"unknown field": `{"heron":1,"apps":[],"run":"rm -rf ~"}`,
		"newer version": `{"heron":2,"apps":[]}`,
		"no apps":       `{"heron":1}`,
		"not json":      `cask zed`,
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := fileEngine(t, "y\n")
			file := filepath.Join(t.TempDir(), "in.json")
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if err := e.ImportProfile("x", file, true); err == nil {
				t.Fatal("accepted")
			}
			if _, err := os.Stat(filepath.Join(e.Paths.Config, "profiles")); !os.IsNotExist(err) {
				t.Fatal("wrote to the configuration folder")
			}
		})
	}
}

func TestExportImportFolder(t *testing.T) {
	e, out := fileEngine(t, "")
	if err := e.writeProfile("vm", Bundle{Heron: 1, Apps: []string{"cask zed"}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := e.ExportProfile("vm", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vm.json")); err != nil {
		t.Fatal("folder export didn't write vm.json:", out.String())
	}
	other, _ := fileEngine(t, "")
	if err := other.ImportProfile("vm", dir, false); err != nil {
		t.Fatal(err)
	}
	if b, err := other.readProfile("vm"); err != nil || len(b.Apps) != 1 {
		t.Fatal(b, err)
	}
}
