package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/status"
)

func TestUninstallCommands(t *testing.T) {
	entries := []manifest.Entry{
		{Kind: "cask", Name: "visual-studio-code"},
		{Kind: "brew", Name: "postgresql@17", Service: true},
		{Kind: "brew", Name: "owner/tap/tool; $(touch nope)"},
		{Kind: "tap", Name: "owner/tap"},
		{Kind: "npm", Name: "prettier"},
	}
	got, skipped := uninstallCommands("/opt/homebrew/bin/brew", entries)
	want := [][]string{
		{"/opt/homebrew/bin/brew", "uninstall", "--cask", "visual-studio-code"},
		{"/opt/homebrew/bin/brew", "services", "stop", "postgresql@17"},
		{"/opt/homebrew/bin/brew", "uninstall", "--formula", "postgresql@17"},
		{"/opt/homebrew/bin/brew", "uninstall", "--formula", "owner/tap/tool; $(touch nope)"},
		{"/opt/homebrew/bin/brew", "untap", "owner/tap"},
	}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(skipped, []string{"npm prettier"}) {
		t.Fatalf("commands = %v, skipped = %v", got, skipped)
	}
	if got, skipped := uninstallCommands("brew", nil); len(got) != 0 || len(skipped) != 0 {
		t.Fatalf("empty selection: commands = %v, skipped = %v", got, skipped)
	}
}

func TestUninstallSelectionAndConfirmation(t *testing.T) {
	m := New(Data{Bin: "/fake/brew"})
	m.items = []status.Item{
		{Entry: manifest.Entry{Kind: "cask", Name: "highlighted"}, Status: "installed"},
		{Entry: manifest.Entry{Kind: "brew", Name: "selected", Service: true}, Status: "installed"},
		{Entry: manifest.Entry{Kind: "brew", Name: "missing"}, Status: "missing"},
		{Entry: manifest.Entry{Kind: "tap", Name: "owner/tap"}, Status: "trusted"},
		{Entry: manifest.Entry{Kind: "npm", Name: "prettier"}, Status: "installed"},
	}
	m.drift = []manifest.Entry{{Kind: "cask", Name: "drift"}}
	for _, cursor := range []int{1, 2, 3, 4, 5} {
		m.cursor = cursor
		m, _ = press(m, " ")
	}
	m.cursor = 0
	// Selected installed entries still count when they are hidden by the filter.
	m.filter = "highlighted"
	m, cmd := press(m, "u")
	if cmd != nil || m.confirm != "Uninstall selected, owner/tap? y/N" || m.action == nil {
		t.Fatalf("confirmation = %q, command = %v", m.confirm, cmd != nil)
	}
	if !strings.Contains(m.View(), "Skipped unsupported kinds: npm prettier") {
		t.Fatal(m.View())
	}
	m, cmd = press(m, "n")
	if cmd != nil || m.confirm != "" || m.action != nil || !m.selected["brew:selected"] {
		t.Fatal("cancelling must preserve selection and run no command")
	}
	m, _ = press(m, "u")
	m, cmd = press(m, "y")
	if cmd == nil || m.confirm != "" || m.action != nil {
		t.Fatal("confirmation must start the process and clear pending confirmation")
	}
}

func TestUninstallHighlightedAndIneligibleRows(t *testing.T) {
	for _, tt := range []struct {
		name, kind, state string
		tab               int
		drift             bool
		confirm           bool
		skipped           bool
	}{
		{name: "installed cask", kind: "cask", state: "installed", confirm: true},
		{name: "installed formula", kind: "brew", state: "installed", confirm: true},
		{name: "trusted tap", kind: "tap", state: "trusted", confirm: true},
		{name: "installed tap", kind: "tap", state: "installed", confirm: true},
		{name: "missing", kind: "brew", state: "missing"},
		{name: "outside Homebrew", kind: "cask", state: "installed outside Homebrew"},
		{name: "untapped", kind: "tap", state: "trusted, not tapped yet"},
		{name: "untrusted tap", kind: "tap", state: "needs trust"},
		{name: "unsupported", kind: "npm", state: "installed", skipped: true},
		{name: "drift", kind: "cask", drift: true},
		{name: "other tab", kind: "cask", state: "installed", tab: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := New(Data{Bin: "/fake/brew"})
			m.tab = tt.tab
			e := manifest.Entry{Kind: tt.kind, Name: "example"}
			if tt.drift {
				m.drift = []manifest.Entry{e}
			} else {
				m.items = []status.Item{{Entry: e, Status: tt.state}}
			}
			m, cmd := press(m, "u")
			if cmd != nil || (m.confirm != "") != tt.confirm {
				t.Fatalf("confirmation = %q, command = %v", m.confirm, cmd != nil)
			}
			if !tt.confirm && tt.tab == 0 && !strings.Contains(m.View(), "Select installed apps with Space, then press u") {
				t.Fatal(m.View())
			}
			if tt.skipped && !strings.Contains(m.notice, "npm example") {
				t.Fatal(m.notice)
			}
		})
	}
	m, cmd := press(New(Data{}), "u")
	if cmd != nil || m.confirm != "" || m.notice == "" {
		t.Fatal("empty Homebrew tab must show guidance")
	}
}

func TestUninstallCompletion(t *testing.T) {
	for _, tt := range []struct {
		name      string
		msg       uninstallCompleted
		continues bool
	}{
		{name: "success"},
		{name: "failure", msg: uninstallCompleted{err: errors.New("uninstall failed"), remaining: [][]string{{"/fake/brew", "untap", "owner/tap"}}}},
		{name: "next entry", msg: uninstallCompleted{remaining: [][]string{{"/fake/brew", "untap", "owner/tap"}}}, continues: true},
		{name: "service failure ignored", msg: uninstallCompleted{err: errors.New("not running"), ignoreFailure: true, remaining: [][]string{{"/fake/brew", "uninstall", "--formula", "postgresql@17"}}}, continues: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			loaded := false
			e := manifest.Entry{Kind: "cask", Name: "example"}
			m := New(Data{State: t.TempDir(), Reload: func() ([]manifest.Entry, error) {
				loaded = true
				return []manifest.Entry{e}, nil
			}})
			m.selected["cask:example"] = true
			m.notice = "Skipped unsupported kinds: npm prettier"
			updated, cmd := m.Update(tt.msg)
			m = updated.(Model)
			if cmd == nil {
				t.Fatal("expected next process or reload")
			}
			if tt.continues {
				if !m.selected["cask:example"] || loaded {
					t.Fatal("selection and data must remain until the final uninstall finishes")
				}
				return
			}
			if len(m.selected) != 0 {
				t.Fatal("completion must clear selection")
			}
			msg := cmd()
			updated, _ = m.Update(msg)
			m = updated.(Model)
			if !loaded || !reflect.DeepEqual(m.data.Entries, []manifest.Entry{e}) {
				t.Fatal("completion must reload and retain manifest entries")
			}
			if !errors.Is(m.err, tt.msg.err) {
				t.Fatalf("error = %v, want %v", m.err, tt.msg.err)
			}
			if tt.msg.err == nil && (!strings.Contains(m.View(), "Uninstalled. They stay in heron.txt; remove with heron release <name>") || !strings.Contains(m.notice, "npm prettier")) {
				t.Fatal(m.View())
			}
		})
	}
}

func TestUninstallFooter(t *testing.T) {
	if got := (homeTab{}).footer(); got != "i install selected • u uninstall • a add drift • t trust tap" {
		t.Fatal(got)
	}
	m := New(Data{})
	m.width = 200
	if !strings.Contains(m.View(), "u Uninstall") {
		t.Fatal(m.View())
	}
	m.help = true
	if !strings.Contains(m.View(), "u uninstall") {
		t.Fatal(m.View())
	}
}
