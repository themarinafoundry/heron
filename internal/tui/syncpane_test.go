package tui

import (
	"errors"
	"io"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
)

type paneFake struct {
	ready         bool
	comparison    syncengine.Comparison
	incoming      syncengine.Incoming
	err           error
	pushes, pulls int
}

func (f *paneFake) Ready() bool                             { return f.ready }
func (f *paneFake) Compare() (syncengine.Comparison, error) { return f.comparison, f.err }
func (f *paneFake) Push() error                             { f.pushes++; return f.err }
func (f *paneFake) Pull() (syncengine.Incoming, error)      { f.pulls++; return f.incoming, f.err }
func (f *paneFake) Profile() string                         { return "custom-vm" }
func paneFixture() (SyncPane, *paneFake, *[][]string, *[][]string) {
	f := &paneFake{ready: true, comparison: syncengine.Comparison{Initialized: true}}
	argv, env := new([][]string), new([][]string)
	m := SyncPane{engine: f, executable: "/path with spaces/heron", config: "/config", state: "/state", width: 100, height: 24}
	m.execProcess = func(c *exec.Cmd, cb tea.ExecCallback) tea.Cmd {
		*argv = append(*argv, c.Args)
		*env = append(*env, c.Env)
		return func() tea.Msg { return cb(nil) }
	}
	return m, f, argv, env
}

// paneDeliver runs cmd and delivers its message, unwrapping batches and skipping the
// spinner's ticks, which only animate the loader.
func paneDeliver(m SyncPane, cmd tea.Cmd) (SyncPane, tea.Cmd) {
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = nil
		for _, c := range batch {
			if c == nil {
				continue
			}
			if got := c(); got != nil {
				if _, tick := got.(spinner.TickMsg); !tick {
					msg = got
				}
			}
		}
	}
	v, c := m.Update(msg)
	return v.(SyncPane), c
}
func panePress(m SyncPane, k string) (SyncPane, tea.Cmd) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	switch k {
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	}
	v, c := m.Update(msg)
	return v.(SyncPane), c
}

func TestSyncPanePushCapturesAndRefreshes(t *testing.T) {
	m, f, argv, env := paneFixture()
	var cmd tea.Cmd
	m, _ = paneDeliver(m, m.Init())
	m, cmd = panePress(m, "p")
	if f.pushes != 0 || len(*argv) != 0 {
		t.Fatal("action before preflight")
	}
	m, cmd = paneDeliver(m, cmd)
	if len(*argv) != 1 {
		t.Fatal(*argv)
	}
	m, cmd = paneDeliver(m, cmd)
	m, cmd = paneDeliver(m, cmd)
	m, _ = paneDeliver(m, cmd)
	if f.pushes != 1 || m.status != "Pushed to GitHub." || m.busy {
		t.Fatal(m.status, f.pushes)
	}
	if !reflect.DeepEqual((*argv)[0], []string{m.executable, "capture"}) {
		t.Fatal(*argv)
	}
	for _, want := range []string{"HERON_CONFIG_DIR=/config", "HERON_STATE_DIR=/state", "HERON_SYNC_PANE_CAPTURE=1"} {
		if !strings.Contains(strings.Join((*env)[0], "\n"), want) {
			t.Fatal(*env)
		}
	}
}

func TestSyncPanePushRefusesIncomingBeforeCapture(t *testing.T) {
	m, f, argv, _ := paneFixture()
	m, _ = paneDeliver(m, m.Init())
	f.comparison.Incoming = 1
	m, cmd := panePress(m, "p")
	m, cmd = paneDeliver(m, cmd)
	if cmd != nil || len(*argv) != 0 || f.pushes != 0 || m.err == nil || !strings.Contains(m.err.Error(), "Pull first") {
		t.Fatal(m, *argv)
	}
}

func TestSyncPanePullAndRestoreCommands(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		t.Run(answer, func(t *testing.T) {
			m, f, argv, _ := paneFixture()
			f.incoming = syncengine.Incoming{Count: 1}
			m, _ = paneDeliver(m, m.Init())
			m, cmd := panePress(m, "l")
			m, cmd = paneDeliver(m, cmd)
			if !strings.Contains(m.View(), "Restore settings from profile custom-vm on this Mac? y/N") {
				t.Fatal(m.View())
			}
			m, _ = paneDeliver(m, cmd)
			m, cmd = panePress(m, answer)
			if answer == "n" {
				if cmd != nil || len(*argv) > 0 {
					t.Fatal("decline executed commands")
				}
				return
			}
			m, cmd = paneDeliver(m, cmd)
			m, _ = paneDeliver(m, cmd)
			want := [][]string{{m.executable, "restore"}}
			if !reflect.DeepEqual(*argv, want) || m.offerRestore || m.busy {
				t.Fatal(*argv, m)
			}
		})
	}
	m, _, _, _ := paneFixture()
	m, _ = paneDeliver(m, m.Init())
	m, cmd := panePress(m, "l")
	m, _ = paneDeliver(m, cmd)
	if m.status != "Nothing new on GitHub." || !m.offerRestore {
		t.Fatal(m)
	}
}

func TestSyncPaneSetupCommands(t *testing.T) {
	for _, tt := range []struct{ key, value, flag, want string }{{"c", "", "--create", "heron-config"}, {"c", "my config", "--create", "my config"}, {"o", "https://github.com/test/config.git", "--clone", "https://github.com/test/config.git"}} {
		t.Run(tt.key+tt.value, func(t *testing.T) {
			m, f, argv, _ := paneFixture()
			m.setup = true
			f.ready = false
			if !strings.Contains(m.View(), "Connect heron to a private GitHub repository") {
				t.Fatal(m.View())
			}
			m, _ = panePress(m, tt.key)
			m, _ = panePress(m, tt.value)
			m, cmd := panePress(m, "enter")
			want := [][]string{{m.executable, "sync", "init", tt.flag, tt.want}}
			if !reflect.DeepEqual(*argv, want) {
				t.Fatal(*argv)
			}
			f.ready = true
			m, cmd = paneDeliver(m, cmd)
			m, _ = paneDeliver(m, cmd)
			if m.setup || !m.loaded || m.inputKind != "" {
				t.Fatal(m)
			}
		})
	}
	m, _, argv, _ := paneFixture()
	m.setup = true
	m, _ = panePress(m, "o")
	m, cmd := panePress(m, "enter")
	if cmd != nil || m.err == nil || len(*argv) > 0 {
		t.Fatal("empty clone accepted")
	}
	m, _ = panePress(m, "esc")
	if m.inputKind != "" {
		t.Fatal("escape did not cancel input")
	}
}

func TestSyncPaneRenderingAndNavigation(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI)
	defer lipgloss.SetColorProfile(previous)
	m, f, _, _ := paneFixture()
	f.comparison = syncengine.Comparison{Initialized: true, Unpushed: 2, Incoming: 1, Hosts: []string{"office"}, Files: []syncengine.FileDiff{{Path: "heron.txt", Lines: []string{"+ cask local", "- cask remote"}}, {Profile: "vm", Path: "settings/app/home/prefs", Lines: []string{"+ theme=dark"}}}}
	m, _ = paneDeliver(m, m.Init())
	view := m.View()
	for _, want := range []string{"2 local commit(s) to push, 1 incoming commit(s) from office", "+ only on this Mac   - only on GitHub", "heron.txt", "profile vm: settings/app/home/prefs", "p Push", "l Pull", "? Help", "q Quit", "\x1b[32m+ cask local", "\x1b[31m- cask remote"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %q", want, view)
		}
	}
	m.height = 9
	for _, k := range []string{"down", "pgdown", "G"} {
		m, _ = panePress(m, k)
		if m.scroll == 0 {
			t.Fatal(k)
		}
	}
	m, _ = panePress(m, "g")
	if m.scroll != 0 {
		t.Fatal(m.scroll)
	}
	m, _ = panePress(m, "pgdown")
	m, _ = panePress(m, "pgup")
	if m.scroll != 0 {
		t.Fatal(m.scroll)
	}
	m, _ = panePress(m, "?")
	if !m.help || !strings.Contains(m.View(), "g/G top/bottom") {
		t.Fatal(m.View())
	}
	m.err = errors.New("network error")
	if !strings.Contains(m.View(), "\x1b[31mnetwork error") {
		t.Fatal(m.View())
	}
	for _, k := range []string{"q", "esc"} {
		_, cmd := panePress(m, k)
		if cmd == nil || cmd() != tea.Quit() {
			t.Fatal("quit", k)
		}
	}
}

func TestSyncPaneErrorsStopSequence(t *testing.T) {
	m, _, argv, _ := paneFixture()
	m.busy = true
	v, cmd := m.Update(syncPaneProcessMsg{kind: "capture", err: errors.New("capture failed")})
	m = v.(SyncPane)
	if cmd != nil || m.err == nil || m.busy || len(*argv) > 0 {
		t.Fatal(m)
	}
	v, cmd = m.Update(syncPaneProcessMsg{kind: "restore", err: errors.New("restore failed")})
	if cmd != nil || v.(SyncPane).err == nil || len(*argv) > 0 {
		t.Fatal("kept going after a failed restore")
	}
	m, _, _, _ = paneFixture()
	m, _ = paneDeliver(m, m.Init())
	if !strings.Contains(m.View(), "This Mac and GitHub match.") {
		t.Fatal(m.View())
	}
}

func TestSyncPaneKeepsSubprocessGitHint(t *testing.T) {
	m, _, _, _ := paneFixture()
	m.execProcess = func(c *exec.Cmd, callback tea.ExecCallback) tea.Cmd {
		_, _ = io.WriteString(c.Stderr, "Check the address. Run gh auth login, then try again.\n")
		return func() tea.Msg { return callback(errors.New("exit status 1")) }
	}
	msg := m.process("init", "sync", "init", "--clone", "bad-url")()
	v, _ := m.Update(msg)
	m = v.(SyncPane)
	if m.err == nil || !strings.Contains(m.View(), "Run gh auth login") {
		t.Fatal(m.View())
	}
}

func TestSyncPaneLoaderIsACircleWithoutText(t *testing.T) {
	m, _, _, _ := paneFixture()
	m.spin, m.busy = newLoader(), true
	m.status = "Fetching GitHub…"
	view := ansi.Strip(m.View())
	if !strings.ContainsAny(view, "◜◠◝◞◡◟") {
		t.Fatal("no circle", view)
	}
	for _, text := range []string{"Fetching", "…", "local commit(s)"} {
		if strings.Contains(view, text) {
			t.Fatalf("%q shown while loading:\n%s", text, view)
		}
	}
	m, _ = paneDeliver(m, m.Init())
	if m.busy || strings.ContainsAny(ansi.Strip(m.View()), "◜◠◝◞◡◟") {
		t.Fatal("circle still shown after loading")
	}
}
