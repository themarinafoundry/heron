package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"github.com/themarinafoundry/heron/internal/status"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func press(m Model, key string) (Model, tea.Cmd) {
	var k tea.KeyMsg
	switch key {
	case "enter":
		k = tea.KeyMsg{Type: tea.KeyEnter}
	case " ":
		k = tea.KeyMsg{Type: tea.KeySpace}
	default:
		k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
	v, c := m.Update(k)
	return v.(Model), c
}
func TestNavigationAndActions(t *testing.T) {
	dir := t.TempDir()
	m := New(Data{Bin: "/fake/brew", State: dir, Manifest: filepath.Join(dir, "heron.txt")})
	m.items = []status.Item{{Entry: manifest.Entry{Kind: "tap", Name: "third/tap"}, Status: "needs trust"}, {Entry: manifest.Entry{Kind: "brew", Name: "foo"}, Status: "missing"}}
	m.apps = []scan.App{{Path: "/Applications/Foo.app", Cask: &scan.Cask{Token: "foo"}, Prediction: "adopt OK"}}
	var cmd tea.Cmd
	m, cmd = press(m, "t")
	if cmd != nil || m.confirm == "" {
		t.Fatal("trust must confirm")
	}
	m, cmd = press(m, "y")
	if cmd == nil {
		t.Fatal("confirmed trust did not produce command")
	}
	m.cursor = 1
	m, _ = press(m, " ")
	m, cmd = press(m, "i")
	if cmd != nil || m.confirm == "" {
		t.Fatal("install must confirm")
	}
	m, cmd = press(m, "n")
	if cmd != nil {
		t.Fatal("rejected install produced command")
	}
	m, cmd = press(m, "i")
	m, cmd = press(m, "y")
	if cmd == nil {
		t.Fatal("confirmed install did not produce command")
	}
	m, _ = press(m, "2")
	if m.tab != 1 {
		t.Fatal(m.tab)
	}
	for _, key := range []string{"enter", "f"} {
		m, cmd = press(m, key)
		if cmd != nil || m.confirm == "" {
			t.Fatal(key, "must confirm")
		}
		m, cmd = press(m, "y")
		if cmd == nil {
			t.Fatal(key, "confirmation missing command")
		}
	}
	m, _ = press(m, "/")
	m, _ = press(m, "xyz")
	if len(m.rows()) != 0 {
		t.Fatal("filter failed")
	}
	m.filtering = false
	m.filter = ""
	m, _ = press(m, "s")
	b, e := os.ReadFile(filepath.Join(dir, "skipped-apps"))
	if e != nil || !strings.Contains(string(b), "/Applications/Foo.app") {
		t.Fatal(string(b), e)
	}
}
