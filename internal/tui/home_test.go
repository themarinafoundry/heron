package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/themarinafoundry/heron/internal/manifest"
)

func homeEntry(kind, name string) manifest.Entry { return manifest.Entry{Kind: kind, Name: name} }
func homePress(m Home, key string) (Home, tea.Cmd) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	}
	model, cmd := m.Update(msg)
	return model.(Home), cmd
}
func homeFixture(t *testing.T) Home {
	t.Helper()
	d := HomeData{
		Exe: "/path with spaces/heron",
		Profiles: func() ([]HomeProfile, string, error) {
			return []HomeProfile{{Name: "default"}, {Name: "vm"}}, "default", nil
		},
		Installed: func() ([]manifest.Entry, error) {
			return []manifest.Entry{homeEntry("cask", "zed"), homeEntry("brew", "jq")}, nil
		},
		ProfileApps: func(name string) ([]manifest.Entry, error) {
			if name == "vm" {
				return []manifest.Entry{homeEntry("brew", "ripgrep")}, nil
			}
			return []manifest.Entry{homeEntry("cask", "zed"), homeEntry("cask", "ghostty")}, nil
		},
	}
	m := NewHome(d)
	next, _ := m.Update(m.Init()())
	return next.(Home)
}
func TestHomeRows(t *testing.T) {
	installed := []manifest.Entry{homeEntry("cask", "zed"), homeEntry("brew", "jq"), homeEntry("cask", "arc"), homeEntry("tap", "example/tap")}
	apps := []manifest.Entry{homeEntry("cask", "vendor/tap/zed"), homeEntry("brew", "tools/tap/jq"), homeEntry("cask", "ghostty"), homeEntry("tap", "other/tap")}
	apps[0].Settings = true
	rows := homeRows(installed, apps)
	if len(rows) != 4 {
		t.Fatalf("rows: %+v", rows)
	}
	for i, want := range []homeState{homeInProfile, homeInProfile, homeOutsideProfile, homeMissing} {
		if rows[i].state != want {
			t.Errorf("row %d state %v want %v", i, rows[i].state, want)
		}
		color := []string{"2", "3", "1"}[int(want)]
		if homeRowStyle(rows[i].state).GetForeground() != lipgloss.Color(color) {
			t.Errorf("row %d color", i)
		}
	}
	if !reflect.DeepEqual(rows[0].entry, apps[0]) {
		t.Fatal("lost full profile entry")
	}
	if homeSame(homeEntry("brew", "zed"), homeEntry("cask", "zed")) {
		t.Fatal("matched different kinds")
	}
}
func TestHomeSpaceAndConfirmation(t *testing.T) {
	m := homeFixture(t)
	m.pane = 1
	var added, removed []string
	m.data.Add = func(profile string, e manifest.Entry) error { added = append(added, profile+":"+e.Name); return nil }
	m.data.Remove = func(profile string, e manifest.Entry) error {
		removed = append(removed, profile+":"+e.Name)
		return nil
	}
	m.cursor = 1 // installed outside the profile
	var cmd tea.Cmd
	m, cmd = homePress(m, " ")
	if cmd == nil || !m.busy {
		t.Fatal("add not queued")
	}
	if done := cmd().(homeDone); done.err != nil {
		t.Fatal(done.err)
	}
	if !reflect.DeepEqual(added, []string{"default:jq"}) {
		t.Fatal(added)
	}
	m.busy = false
	m.cursor = 0
	m, cmd = homePress(m, " ")
	if cmd != nil || m.confirm == "" {
		t.Fatal("remove must confirm")
	}
	m, cmd = homePress(m, "n")
	if cmd != nil || m.confirm != "" || len(removed) > 0 {
		t.Fatal("decline removed entry")
	}
	m, _ = homePress(m, " ")
	m, cmd = homePress(m, "y")
	if cmd == nil || !m.busy {
		t.Fatal("confirm did not queue remove")
	}
	cmd()
	if !reflect.DeepEqual(removed, []string{"default:zed"}) {
		t.Fatal(removed)
	}
	m.busy = false
	m.cursor = 2
	m, cmd = homePress(m, " ")
	if cmd != nil || !m.marked["cask:ghostty"] {
		t.Fatal("red row did not mark")
	}
	if !strings.Contains(m.View(), "[+]") {
		t.Fatal(m.View())
	}
	m, _ = homePress(m, " ")
	if m.marked["cask:ghostty"] {
		t.Fatal("red row did not unmark")
	}
}
func TestHomeFocusAndProfiles(t *testing.T) {
	m := homeFixture(t)
	m, _ = homePress(m, "down")
	if m.profileName() != "vm" || m.rows()[0].state != homeOutsideProfile {
		t.Fatal("comparison did not change")
	}
	m, _ = homePress(m, "tab")
	m, _ = homePress(m, "j")
	if m.pane != 1 || m.profileName() != "vm" || m.cursor != 1 {
		t.Fatal("wrong pane moved")
	}
	m, _ = homePress(m, "left")
	var cmd tea.Cmd
	m, cmd = homePress(m, "enter")
	if cmd != nil || m.confirm != "Switch this Mac to profile vm? y/N" {
		t.Fatal(m.confirm)
	}
	m, cmd = homePress(m, "n")
	if cmd != nil || m.busy {
		t.Fatal("declined switch queued")
	}
	m, _ = homePress(m, "enter")
	m, cmd = homePress(m, "y")
	if cmd == nil || !m.busy {
		t.Fatal("confirmed switch did not queue")
	}
}
func TestHomeCommandArgs(t *testing.T) {
	es := []manifest.Entry{homeEntry("cask", "vendor/tap/zed"), homeEntry("brew", "name with spaces")}
	tests := []struct {
		action string
		es     []manifest.Entry
		want   []string
	}{
		{"i", es, []string{"land", "--profile", "vm", "vendor/tap/zed", "name with spaces"}},
		{"r", es, []string{"restore", "vendor/tap/zed", "name with spaces"}},
		{"u", es, []string{"uninstall", "--keep", "vendor/tap/zed", "name with spaces"}},
		{"switch", nil, []string{"profile", "use", "vm"}},
		{"s", nil, []string{"sync"}}, {"i", nil, nil}, {"r", nil, nil}, {"u", nil, nil},
	}
	for _, tt := range tests {
		if got := homeCommandArgs(tt.action, "vm", tt.es); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s = %q, want %q", tt.action, got, tt.want)
		}
	}
}
func TestHomeActionsAndMarks(t *testing.T) {
	for _, key := range []string{"i", "r", "u", "s"} {
		t.Run(key, func(t *testing.T) {
			m := homeFixture(t)
			m.pane = 1
			if key == "i" {
				m.cursor = 2
			}
			m, cmd := homePress(m, key)
			if key == "u" {
				if cmd != nil || m.confirm == "" {
					t.Fatal("uninstall skipped confirmation")
				}
				m, cmd = homePress(m, "y")
			}
			if cmd == nil || !m.busy {
				t.Fatal("command not queued")
			}
		})
	}
	m := homeFixture(t)
	m.pane = 1
	m, _ = homePress(m, "m")
	m.cursor = 1
	m, _ = homePress(m, "m")
	m.cursor = 2
	if len(m.selected(true)) != 2 || len(m.selected(false)) != 1 {
		t.Fatal("marked and highlighted selection")
	}
	m.filter = "ghostty"
	if len(m.selected(true)) != 2 {
		t.Fatal("filter discarded marks")
	}
}
func TestHomeEmptyAndErrors(t *testing.T) {
	m := NewHome(HomeData{})
	next, _ := m.Update(m.Init()())
	m = next.(Home)
	if len(m.profiles) != 1 || m.profileName() != "default" {
		t.Fatal(m.profiles)
	}
	m.data.Profiles = func() ([]HomeProfile, string, error) { return nil, "", errors.New("broken") }
	next, _ = m.Update(m.load()())
	m = next.(Home)
	if m.err == nil || m.busy {
		t.Fatal("load failure not shown")
	}
}
func TestHomeFilterAndLayout(t *testing.T) {
	m := homeFixture(t)
	m, _ = homePress(m, "/")
	m, _ = homePress(m, "é")
	m, _ = homePress(m, "backspace")
	m, _ = homePress(m, "ghostty")
	m, _ = homePress(m, "enter")
	if len(m.rows()) != 1 || m.rows()[0].state != homeMissing {
		t.Fatal("filter")
	}
	if view := m.View(); !strings.Contains(view, "m Mark") || !strings.Contains(view, "? Help") || !strings.Contains(view, "s Sync") {
		t.Fatal("footer keys hidden at 80 columns", view)
	}
	for _, width := range []int{80, 50, 30} {
		m.width = width
		for _, line := range strings.Split(strings.TrimSuffix(m.View(), "\n"), "\n") {
			if lipgloss.Width(line) > width {
				t.Fatalf("width %d: %q", width, line)
			}
		}
	}
	m.filter = ""
	m.height = 10
	for i := 0; i < 25; i++ {
		m.installed = append(m.installed, homeEntry("brew", strings.Repeat("a", i+1)))
	}
	m.cursor = len(m.rows()) - 1
	if !strings.Contains(m.View(), "ghostty") || strings.Contains(m.View(), "[x] cask zed") {
		t.Fatal("cursor did not scroll", m.View())
	}
}

func TestHomeProfileColumnsAlign(t *testing.T) {
	m := homeFixture(t)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	view := next.(Home).View()
	if !strings.Contains(view, "> ● default") || !strings.Contains(view, "    vm") {
		t.Fatal(view)
	}
}
