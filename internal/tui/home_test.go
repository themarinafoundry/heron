package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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
		Differs: func(name string) (map[string][]string, error) {
			if name == "default" {
				return map[string][]string{"zed": {"~ zed settings", "    ~ ~/.config/zed/settings.json", `        ~ theme: "a" → "b"`}}, nil
			}
			return nil, nil
		},
	}
	m := NewHome(d)
	next, _ := m.Update(m.load()())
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

// runCmd runs a command and any batch it returns, feeding messages back until none remain.
func runCmd(t *testing.T, m Home, cmd tea.Cmd) (Home, bool) {
	t.Helper()
	quit := false
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case tea.QuitMsg:
			quit = true
		case spinner.TickMsg:
			// the spinner animates forever; one tick is enough
		default:
			next, more := m.Update(msg)
			m = next.(Home)
			queue = append(queue, more)
		}
	}
	return m, quit
}

func TestHomeSpaceMarksWithoutWriting(t *testing.T) {
	m := homeFixture(t)
	writes := 0
	m.data.Add = func(string, manifest.Entry) error { writes++; return nil }
	m.data.Remove = func(string, manifest.Entry) error { writes++; return nil }
	m.pane = 1
	m.cursor = 1 // jq: installed, not in the profile
	m, cmd := homePress(m, " ")
	if cmd != nil || writes != 0 {
		t.Fatal("Space must only mark")
	}
	m.cursor = 0 // zed: in the profile
	m, _ = homePress(m, " ")
	view := m.View()
	if !strings.Contains(view, "[+] brew jq") || !strings.Contains(view, "[-] cask zed") || !strings.Contains(view, "2 change(s) marked") {
		t.Fatal(view)
	}
	m, _ = homePress(m, " ") // unmark zed
	if strings.Contains(m.View(), "[-] cask zed") || len(m.pending) != 1 {
		t.Fatal("unmark")
	}
	// Marks belong to the profile they were made in.
	m.pane = 0
	m, _ = homePress(m, "down")
	if strings.Contains(m.View(), "[+] brew jq") {
		t.Fatal("vm shows default's marks")
	}
}

func TestHomeQuitAsksToSave(t *testing.T) {
	for _, tc := range []struct {
		key           string
		writes, syncs int
		quit          bool
	}{{"y", 2, 1, true}, {"n", 0, 0, true}, {"esc", 0, 0, false}} {
		t.Run(tc.key, func(t *testing.T) {
			m := homeFixture(t)
			var got []string
			syncs := 0
			m.data.Add = func(p string, e manifest.Entry) error { got = append(got, "+"+p+":"+e.Name); return nil }
			m.data.Remove = func(p string, e manifest.Entry) error { got = append(got, "-"+p+":"+e.Name); return nil }
			m.data.Sync = func() error { syncs++; return nil }
			m.pane = 1
			m.cursor = 1
			m, _ = homePress(m, " ")
			m.cursor = 2 // ghostty: in the profile, not installed
			m, _ = homePress(m, " ")
			m, cmd := homePress(m, "q")
			if cmd != nil || !strings.Contains(m.View(), "Save 2 change(s)") {
				t.Fatal("q must ask first", m.View())
			}
			m, cmd = homePress(m, tc.key)
			m, quit := runCmd(t, m, cmd)
			if len(got) != tc.writes || syncs != tc.syncs || quit != tc.quit {
				t.Fatalf("writes %v syncs %d quit %v", got, syncs, quit)
			}
			if tc.key == "y" && (got[0] != "+default:jq" || got[1] != "-default:ghostty") {
				t.Fatal(got)
			}
		})
	}
	// Nothing marked: q quits straight away.
	m := homeFixture(t)
	if _, cmd := homePress(m, "q"); cmd == nil {
		t.Fatal("q did not quit")
	}
}

func TestHomeSaveFailureKeepsScreen(t *testing.T) {
	m := homeFixture(t)
	m.data.Add = func(string, manifest.Entry) error { return nil }
	m.data.Sync = func() error { return errors.New("no network") }
	m.pane, m.cursor = 1, 1
	m, _ = homePress(m, " ")
	m, _ = homePress(m, "q")
	m, cmd := homePress(m, "y")
	m, quit := runCmd(t, m, cmd)
	if quit || !strings.Contains(m.View(), "no network") || !strings.Contains(m.View(), "not recorded") {
		t.Fatal(m.View())
	}
	if _, cmd = homePress(m, "q"); cmd == nil {
		t.Fatal("second q must quit")
	}
}

func TestHomeLoadShowsOnlyTheCircle(t *testing.T) {
	m := NewHome(HomeData{})
	if v := strings.TrimSpace(ansi.Strip(m.View())); len([]rune(v)) != 1 || !strings.ContainsAny(v, "◜◠◝◞◡◟") {
		t.Fatalf("%q", v)
	}
	next, cmd := m.Update(m.runStep(0, homeLoaded{})())
	m = next.(Home)
	if cmd == nil || !m.loading() {
		t.Fatal("stopped after the first step")
	}
	m, _ = runCmd(t, m, cmd)
	if m.busy != "" || m.loading() || len(m.profiles) != 1 || m.profileName() != "default" {
		t.Fatal(m.busy, m.profiles)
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
}

func TestHomeErrors(t *testing.T) {
	m := NewHome(HomeData{Profiles: func() ([]HomeProfile, string, error) { return nil, "", errors.New("broken") }})
	next, _ := m.Update(m.load()())
	m = next.(Home)
	if m.err == nil || m.busy != "" || !strings.Contains(m.View(), "broken") {
		t.Fatal("load failure not shown")
	}
}

func TestHomeLayout(t *testing.T) {
	m := homeFixture(t)
	view := m.View()
	for _, want := range []string{"Space [+] add / [-] remove", "q Quit"} {
		if !strings.Contains(view, want) {
			t.Fatal(want, view)
		}
	}
	for _, gone := range []string{"m Mark", "i/r/u", "s Sync", "/ Filter", "? Help"} {
		if strings.Contains(view, gone) {
			t.Fatal(gone, view)
		}
	}
	for _, width := range []int{80, 50, 30} {
		m.width = width
		for _, line := range strings.Split(strings.TrimSuffix(m.View(), "\n"), "\n") {
			if lipgloss.Width(line) > width {
				t.Fatalf("width %d: %q", width, line)
			}
		}
	}
	m.width, m.height = 80, 10
	for i := 0; i < 25; i++ {
		m.installed = append(m.installed, homeEntry("brew", strings.Repeat("a", i+1)))
	}
	m.pane = 1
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

func TestHomeSettingsDiffer(t *testing.T) {
	m := homeFixture(t)
	if !strings.Contains(ansi.Strip(m.View()), "[x] cask zed · settings differ") {
		t.Fatal(m.View())
	}
	var updated []string
	m.data.Update = func(p string, e manifest.Entry) error { updated = append(updated, p+":"+e.Name); return nil }
	m.pane = 1
	m, _ = homePress(m, "enter")
	if v := ansi.Strip(m.View()); !m.detail || !strings.Contains(v, "zed settings: this Mac compared with profile default") || !strings.Contains(v, `~ theme: "a" → "b"`) {
		t.Fatal(v)
	}
	m, _ = homePress(m, "u")
	if m.detail || !strings.Contains(ansi.Strip(m.View()), "[~] cask zed") {
		t.Fatal(m.View())
	}
	m.cursor = 1 // jq: not in the profile, nothing to compare
	m, _ = homePress(m, "u")
	if !strings.Contains(m.View(), "already match") || len(m.pending) != 1 {
		t.Fatal(m.View())
	}
	m, _ = homePress(m, "q")
	m, cmd := homePress(m, "y")
	runCmd(t, m, cmd)
	if len(updated) != 1 || updated[0] != "default:zed" {
		t.Fatal(updated)
	}
}
