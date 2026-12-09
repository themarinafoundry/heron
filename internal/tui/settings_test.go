package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/internal/settings"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type settingsRunner struct{ calls []string }

func (r *settingsRunner) Run(n string, a ...string) ([]byte, error) {
	r.calls = append(r.calls, n)
	if n == "lsappinfo" {
		return []byte("pid = 2"), nil
	}
	return nil, nil
}
func (*settingsRunner) Interactive(string, ...string) error { return nil }
func TestSettingsExclusionAndRunning(t *testing.T) {
	home, conf := t.TempDir(), t.TempDir()
	p, err := policy.New(home)
	if err != nil {
		t.Fatal(err)
	}
	runner := &settingsRunner{}
	e := &settings.Engine{Home: home, Config: conf, Runner: runner, Policy: p}
	file := filepath.Join(home, ".config/zed/settings.json")
	if err = os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte(`{"theme":"dark","api_key":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	all, err := recipes.All()
	if err != nil {
		t.Fatal(err)
	}
	var recipe recipes.Recipe
	for _, r := range all {
		if r.Cask == "zed" {
			recipe = r
		}
	}
	recipe.QuitFirst = true
	items, warnings, err := e.InspectWithWarnings(recipe)
	if err != nil {
		t.Fatal(err)
	}
	m := New(Data{Settings: e, State: t.TempDir()})
	m.tab = 2
	m.settings.apps = []settingsApp{{recipe: recipe}}
	m.settings.pane = 1
	m.settings.items = items
	m.settings.warnings = warnings
	var normal, blocked int = -1, -1
	for i, it := range items {
		if it.Blocked {
			blocked = i
		} else {
			normal = i
		}
	}
	if normal < 0 || blocked < 0 {
		t.Fatalf("items %#v", items)
	}
	m.settings.cursor = normal
	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m = mm.(Model)
	mm, cmd = m.Update(cmd())
	m = mm.(Model)
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	path := filepath.Join(conf, "settings/zed/exclude.txt")
	ex, err := settings.ReadExclusions(path)
	if err != nil || !ex[settings.ExclusionID(items[normal].Source, items[normal].Key)] {
		t.Fatal(ex, err)
	}
	if !settingsRowStyle(m.settings.items[normal], true).GetStrikethrough() || settingsRowStyle(m.settings.items[normal], true).GetForeground() != lipgloss.Color("9") {
		t.Fatal("excluded style")
	}
	t.Log("Settings view:\n" + m.View())
	mm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m = mm.(Model)
	mm, cmd = m.Update(cmd())
	m = mm.(Model)
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	ex, _ = settings.ReadExclusions(path)
	if ex[settings.ExclusionID(items[normal].Source, items[normal].Key)] {
		t.Fatal(ex)
	}
	before, _ := os.ReadFile(path)
	m.settings.cursor = blocked
	mm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m = mm.(Model)
	after, _ := os.ReadFile(path)
	if cmd != nil || string(before) != string(after) || !strings.Contains(m.settings.status, "blocked by policy:") {
		t.Fatal(m.settings.status)
	}
	mm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	m = mm.(Model)
	mm, cmd = m.Update(cmd())
	m = mm.(Model)
	if cmd != nil || m.settings.status != "quit zed first" {
		t.Fatal(m.settings.status)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "lsappinfo" {
		t.Fatal(runner.calls)
	}
}

func TestSettingsFilterKeepsGlobalKeys(t *testing.T) {
	m := Model{tab: 2}
	m.settings.filtering = true
	for _, k := range []string{"q", "1", "?"} {
		got, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = got.(Model)
		if cmd != nil || m.tab != 2 || m.help {
			t.Fatalf("%q escaped the filter", k)
		}
	}
	if m.settings.filter != "q1?" {
		t.Fatalf("filter = %q", m.settings.filter)
	}
}

func TestRestorePreviewKeepsLocalOnly(t *testing.T) {
	d := []settings.SectionDiff{{Source: "s", Changes: []settings.Change{{Kind: '-', Key: "k", Local: "1"}}}}
	if got := diffLines(d, true)[1]; got != "= k = 1 (local only, kept)" {
		t.Fatal(got)
	}
	if got := diffLines(d, false)[1]; got != "- k = 1" {
		t.Fatal(got)
	}
}
