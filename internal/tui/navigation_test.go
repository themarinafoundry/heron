package tui

import (
	"fmt"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/settings"
	"github.com/themarinafoundry/heron/internal/status"
	"github.com/themarinafoundry/heron/recipes"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func nav(m Model, key tea.KeyType) (Model, tea.Cmd) {
	v, c := m.Update(tea.KeyMsg{Type: key})
	return v.(Model), c
}
func TestArrowNavigationAndNesting(t *testing.T) {
	for tab := 0; tab < 4; tab++ {
		m := New(Data{})
		m.tab = tab
		m, _ = nav(m, tea.KeyRight)
		if m.tab != (tab+1)%4 {
			t.Fatalf("right from %d: %d", tab, m.tab)
		}
		m.tab = tab
		m, _ = nav(m, tea.KeyLeft)
		if m.tab != (tab+3)%4 {
			t.Fatalf("left from %d: %d", tab, m.tab)
		}
	}
	m := New(Data{})
	m.tab = 2
	m.settings.apps = []settingsApp{{recipe: recipes.Recipe{Cask: "zed"}}, {recipe: recipes.Recipe{Cask: "other"}}}
	m.settings.app = 1
	m, _ = nav(m, tea.KeyEnter)
	if m.settings.pane != 1 {
		t.Fatal("enter did not open")
	}
	m, _ = nav(m, tea.KeyLeft)
	if m.tab != 2 || m.settings.pane != 1 {
		t.Fatal("left left app")
	}
	m, _ = nav(m, tea.KeyEsc)
	if m.settings.pane != 0 || m.settings.app != 1 {
		t.Fatal("lost app")
	}
	m, _ = nav(m, tea.KeyEnter)
	m, _ = press(m, "q")
	if m.settings.pane != 0 {
		t.Fatal("q did not go back")
	}
	_, cmd := press(m, "q")
	if cmd == nil {
		t.Fatal("q did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("not quit")
	}
	m.settings.filter = "zed"
	m, _ = nav(m, tea.KeyEsc)
	if m.settings.filter != "" || m.settings.pane != 0 {
		t.Fatal("escape did not clear filter")
	}
	called := false
	m.confirm = "Confirm? y/N"
	m.action = func() tea.Cmd { called = true; return nil }
	m, cmd = nav(m, tea.KeyEsc)
	if cmd != nil || called || m.confirm != "" {
		t.Fatal("escape executed confirmation")
	}
}
func TestVisibleCursorFooterAndDumps(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := New(Data{})
	for i := 0; i < 50; i++ {
		m.items = append(m.items, status.Item{Entry: manifest.Entry{Kind: "brew", Name: fmt.Sprintf("item-%02d", i)}, Status: "missing"})
	}
	for _, k := range []tea.KeyType{tea.KeyPgDown, tea.KeyEnd} {
		m, _ = nav(m, k)
		if !strings.Contains(m.View(), fmt.Sprintf("item-%02d", m.cursor)) {
			t.Fatal("cursor hidden")
		}
	}
	m, _ = press(m, "g")
	m, _ = press(m, "G")
	if m.cursor != 49 || !strings.Contains(m.View(), "item-49") {
		t.Fatal("G failed")
	}
	m.cursor = 0
	t.Log("Homebrew 80x24:\n" + m.View())
	m.tab = 2
	m.settings.apps = []settingsApp{{recipe: recipes.Recipe{Cask: "zed", Status: "ready"}, snapshot: true}}
	t.Log("Settings apps 80x24:\n" + m.View())
	m.settings.pane = 1
	m.settings.items = []settings.Item{{Source: "preferences", Key: "theme", Display: "dark", Excluded: true}}
	t.Log("Settings keys 80x24:\n" + m.View())
	m.tab = 3
	t.Log("Sync 80x24:\n" + m.View())
	for tab := 0; tab < 4; tab++ {
		m.tab = tab
		m.width = 60
		if tab == 2 {
			m.settings.pane = 0
		}
		lines := strings.Split(strings.TrimSuffix(m.View(), "\n"), "\n")
		if lipgloss.Width(lines[len(lines)-1]) > 60 || !strings.Contains(lines[len(lines)-1], " | ") {
			t.Fatalf("footer %d: %q", tab, lines[len(lines)-1])
		}
	}
}
