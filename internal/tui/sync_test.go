package tui

import (
	"bytes"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/settings"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func testGit(t *testing.T, args ...string) string {
	t.Helper()
	b, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}
func syncFixture(t *testing.T) (*syncengine.Engine, *syncengine.Engine) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Test")
	t.Setenv("GIT_CONFIG_KEY_1", "user.email")
	t.Setenv("GIT_CONFIG_VALUE_1", "test@example.invalid")
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote.git")
	testGit(t, "init", "--bare", "--initial-branch=main", remote)
	a, err := syncengine.New(config.Paths{Config: filepath.Join(dir, "a"), State: filepath.Join(dir, "state-a")}, brew.ExecRunner{}, new(bytes.Buffer), strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Init("", remote, ""); err != nil {
		t.Fatal(err)
	}
	b, err := syncengine.New(config.Paths{Config: filepath.Join(dir, "b"), State: filepath.Join(dir, "state-b")}, brew.ExecRunner{}, new(bytes.Buffer), strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Init(remote, "", ""); err != nil {
		t.Fatal(err)
	}
	return a, b
}
func putSyncFile(t *testing.T, e *syncengine.Engine, path, body string) {
	t.Helper()
	p := filepath.Join(e.Paths.Config, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func deliver(m Model, cmd tea.Cmd) (Model, tea.Cmd) { v, c := m.Update(cmd()); return v.(Model), c }
func TestSyncTabReview(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	a, b := syncFixture(t)
	putSyncFile(t, a, "heron.txt", "tap third/party\n")
	putSyncFile(t, a, "settings/app/home/.config/app/prefs.json", `{"theme":"dark"}`)
	putSyncFile(t, a, "settings/app/exclude.txt", "section :: key\n")
	if err := a.AutoSync("change"); err != nil {
		t.Fatal(err)
	}
	head := testGit(t, "-C", b.Paths.Config, "rev-parse", "HEAD")
	m := New(Data{Sync: b})
	m.height = 50
	var cmd tea.Cmd
	m, cmd = press(m, "4")
	m, _ = deliver(m, cmd)
	m, cmd = press(m, "a")
	if cmd != nil || m.confirm != "" || !strings.Contains(strings.ToLower(m.sync.status), "fetch first") {
		t.Fatalf("%q %q", m.confirm, m.sync.status)
	}
	m, cmd = press(m, "f")
	if cmd == nil || !m.sync.busy {
		t.Fatal("fetch did not start")
	}
	m, cmd = deliver(m, cmd)
	m, _ = deliver(m, cmd)
	view := m.View()
	t.Log("Sync view after fetch:\n" + view)
	for _, want := range []string{"HIGH", "MEDIUM", "LOW", "third-party tap", "theme", "exclude.txt"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	m, _ = press(m, "a")
	if m.confirm == "" {
		t.Fatal("no confirmation")
	}
	m, cmd = press(m, "n")
	if cmd != nil || testGit(t, "-C", b.Paths.Config, "rev-parse", "HEAD") != head {
		t.Fatal("decline changed HEAD")
	}
	m, _ = press(m, "a")
	m, cmd = press(m, "y")
	if cmd == nil {
		t.Fatal("no accept command")
	}
	m, cmd = deliver(m, cmd)
	m, _ = deliver(m, cmd)
	if testGit(t, "-C", b.Paths.Config, "rev-parse", "HEAD") == head || !strings.Contains(m.sync.status, "Apps changed") || !strings.Contains(m.sync.status, "Settings changed") {
		t.Fatal(m.sync.status)
	}
}
func TestExclusionAutoSync(t *testing.T) {
	a, _ := syncFixture(t)
	before := testGit(t, "-C", a.Paths.Config, "rev-parse", "HEAD")
	m := New(Data{Sync: a, Settings: &settings.Engine{Config: a.Paths.Config}})
	m.tab = 2
	m.settings.pane = 1
	m.settings.items = []settings.Item{{App: "zed", Source: "home", Key: "theme"}}
	_, cmd := press(m, "x")
	if cmd == nil {
		t.Fatal("no exclusion command")
	}
	msg := cmd().(settingsMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if testGit(t, "-C", a.Paths.Config, "rev-parse", "HEAD") == before {
		t.Fatal("exclusion was not committed")
	}
}
