package sync

import (
	"bytes"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitTest(t *testing.T, args ...string) string {
	t.Helper()
	b, e := exec.Command("git", args...).CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %v: %s", args, e, b)
	}
	return strings.TrimSpace(string(b))
}
func setup(t *testing.T) (string, *Engine, *bytes.Buffer) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Test")
	t.Setenv("GIT_CONFIG_KEY_1", "user.email")
	t.Setenv("GIT_CONFIG_VALUE_1", "test@example.invalid")
	d := t.TempDir()
	bare := filepath.Join(d, "remote.git")
	gitTest(t, "init", "--bare", "--initial-branch=main", bare)
	p := config.Paths{Config: filepath.Join(d, "a"), State: filepath.Join(d, "state-a")}
	out := new(bytes.Buffer)
	e, err := New(p, brew.ExecRunner{}, out, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Init("", bare, ""); err != nil {
		t.Fatal(err)
	}
	return bare, e, out
}
func write(t *testing.T, e *Engine, path, body string) {
	t.Helper()
	p := filepath.Join(e.Paths.Config, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func clone(t *testing.T, bare string) (*Engine, *bytes.Buffer) {
	t.Helper()
	d := t.TempDir()
	o := new(bytes.Buffer)
	e, err := New(config.Paths{Config: filepath.Join(d, "b"), State: filepath.Join(d, "state")}, brew.ExecRunner{}, o, strings.NewReader("n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Init(bare, "", ""); err != nil {
		t.Fatal(err)
	}
	return e, o
}
func TestInitCloneAndAutoSync(t *testing.T) {
	bare, a, _ := setup(t)
	b, _ := clone(t, bare)
	if err := b.Init(bare, "", ""); err == nil {
		t.Fatal("clone into populated directory succeeded")
	}
	write(t, a, "heron.txt", "cask brave-browser\n")
	if err := a.AutoSync("add"); err != nil {
		t.Fatal(err)
	}
	head := a.head()
	if head != gitTest(t, "--git-dir", bare, "rev-parse", "main") {
		t.Fatal("not pushed")
	}
	if err := a.AutoSync("clean"); err != nil || a.head() != head {
		t.Fatal("clean sync changed head", err)
	}
	write(t, a, "settings/app/prefs.json", `{"apiKey":"sk-live-secret"}`)
	if err := a.AutoSync("capture"); err == nil || !strings.Contains(err.Error(), "apiKey") || strings.Contains(err.Error(), "sk-live") {
		t.Fatalf("bad policy error: %v", err)
	}
	if a.head() != head {
		t.Fatal("blocked commit was created")
	}
}
func TestReviewAndRejectedPush(t *testing.T) {
	bare, a, out := setup(t)
	b, bout := clone(t, bare)
	write(t, a, "heron.txt", "cask brave-browser\n")
	write(t, a, "settings/app/prefs.json", `{"theme":"dark"}`)
	write(t, a, "settings/app/exclude.txt", "home :: ignore\n")
	if err := a.AutoSync("capture"); err != nil {
		t.Fatal(err)
	}
	before := b.head()
	if err := b.Review(false); err != nil {
		t.Fatal(err)
	}
	text := bout.String()
	if !(strings.Index(text, "HIGH") < strings.Index(text, "MEDIUM") && strings.Index(text, "MEDIUM") < strings.Index(text, "LOW")) {
		t.Fatal(text)
	}
	if b.head() != before {
		t.Fatal("decline changed HEAD")
	}
	if err := b.Review(true); err != nil {
		t.Fatal(err)
	}
	if b.head() != a.head() || b.approved() != a.head() {
		t.Fatal("accept did not update HEAD and approval")
	}
	write(t, b, "local.txt", "local\n")
	if err := b.AutoSync("local"); err != nil {
		t.Fatal(err)
	}
	write(t, a, "other.txt", "other\n")
	if err := a.AutoSync("offline"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "committed locally; will push on next sync") {
		t.Fatal(out.String())
	}
	local := a.head()
	if err := a.Review(true); err != nil {
		t.Fatal(err)
	}
	if a.head() == local {
		t.Fatal("expected rebase")
	}
	if gitTest(t, "--git-dir", bare, "rev-parse", "main") != a.head() {
		t.Fatal("rebased commit not pushed")
	}
}
func TestConflictAborts(t *testing.T) {
	bare, a, _ := setup(t)
	write(t, a, "heron.txt", "cask initial\n")
	if err := a.AutoSync("initial"); err != nil {
		t.Fatal(err)
	}
	b, _ := clone(t, bare)
	write(t, b, "heron.txt", "cask remote\n")
	if err := b.AutoSync("remote"); err != nil {
		t.Fatal(err)
	}
	write(t, a, "heron.txt", "cask local\n")
	if err := a.AutoSync("local"); err != nil {
		t.Fatal(err)
	}
	head := a.head()
	if err := a.Review(true); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("expected conflict: %v", err)
	}
	if a.head() != head {
		t.Fatal("abort changed HEAD")
	}
}

type ghRunner struct {
	brew.ExecRunner
	calls [][]string
	fail  bool
}

func (r *ghRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "gh" {
		r.calls = append(r.calls, append([]string{name}, args...))
		if r.fail {
			return nil, fmt.Errorf("auth failed")
		}
		return []byte("https://github.com/test/private\n"), nil
	}
	return r.ExecRunner.Run(name, args...)
}
func TestCreatePrivate(t *testing.T) {
	_, a, _ := setup(t)
	r := &ghRunner{fail: true}
	a.Runner = r
	if err := a.Init("", "", "name"); err == nil || len(r.calls) != 1 {
		t.Fatal("authentication should fail")
	}
	r.fail = false
	r.calls = nil
	if err := a.Init("", "", "name"); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(r.calls[1], " ")
	if !strings.Contains(got, "gh repo create name --private --source ") || !strings.HasSuffix(got, " --remote origin --push") {
		t.Fatal(got)
	}
}
func TestSafetyGate(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		link             bool
	}{{"email", "note.txt", "person@example.com", false}, {"oversize", "large.txt", strings.Repeat("x", 1024*1024+1), false}, {"symlink", "link", "target", true}} {
		t.Run(tc.name, func(t *testing.T) {
			_, e, _ := setup(t)
			head := e.head()
			if tc.link {
				if err := os.Symlink(tc.body, filepath.Join(e.Paths.Config, tc.path)); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, e, tc.path, tc.body)
			}
			if err := e.AutoSync("test"); err == nil {
				t.Fatal("unsafe content was committed")
			}
			if e.head() != head {
				t.Fatal("HEAD changed")
			}
		})
	}
}

func TestReviewShowsScriptLinesAndValues(t *testing.T) {
	bare, a, _ := setup(t)
	b, bout := clone(t, bare)
	write(t, a, "settings/rex-app/home/.config/rex/init.lua", "rex.theme = \"dark\"\n")
	write(t, a, "settings/zed/home/.config/zed/settings.json", `{"theme":"One Dark"}`)
	if err := a.AutoSync("capture"); err != nil {
		t.Fatal(err)
	}
	if err := b.Review(true); err != nil {
		t.Fatal(err)
	}
	write(t, a, "settings/rex-app/home/.config/rex/init.lua", "rex.theme = \"dark\"\nos.execute(\"open -a Calculator\")\n")
	write(t, a, "settings/zed/home/.config/zed/settings.json", `{"theme":"Ayu Dark"}`)
	if err := a.AutoSync("capture"); err != nil {
		t.Fatal(err)
	}
	bout.Reset()
	if err := b.Review(false); err != nil {
		t.Fatal(err)
	}
	text := bout.String()
	high, medium := strings.Index(text, "HIGH"), strings.Index(text, "MEDIUM")
	script := strings.Index(text, `+ os.execute("open -a Calculator")`)
	if high < 0 || script < high || script > medium {
		t.Fatalf("script change not shown under HIGH:\n%s", text)
	}
	if !strings.Contains(text, `~ theme: "One Dark" → "Ayu Dark"`) {
		t.Fatalf("value change not shown:\n%s", text)
	}
}

func TestIncomingAndAcceptStale(t *testing.T) {
	bare, a, _ := setup(t)
	write(t, a, "settings/zed/prefs.json", `{"theme":"light"}`)
	if err := a.AutoSync("initial"); err != nil {
		t.Fatal(err)
	}
	b, out := clone(t, bare)
	write(t, a, "heron.txt", "tap third/party\n")
	write(t, a, "settings/zed/prefs.json", `{"theme":"dark"}`)
	write(t, a, "settings/zed/init.lua", "print('hello')\n")
	write(t, a, "settings/zed/exclude.txt", "section :: key\n")
	if err := a.AutoSync("changes"); err != nil {
		t.Fatal(err)
	}
	in, err := b.Incoming()
	if err != nil {
		t.Fatal(err)
	}
	if in.Count != 1 || len(in.Log) != 1 || !in.AppsChanged || !in.SettingsChanged {
		t.Fatalf("incoming: %+v", in)
	}
	if err := b.Review(false); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, line := range append(append(append([]string{}, in.Groups.High...), in.Groups.Medium...), in.Groups.Low...) {
		if !strings.Contains(text, "  "+line) {
			t.Fatalf("missing %q in %s", line, text)
		}
	}
	for _, want := range []string{"third-party tap", "+ print('hello')", `~ theme: "light" → "dark"`, "exclude.txt: changed"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	old := b.head()
	write(t, a, "later.txt", "later\n")
	if err := a.AutoSync("later"); err != nil {
		t.Fatal(err)
	}
	if err := b.Accept(in); err == nil || !strings.Contains(err.Error(), "review again") || b.head() != old {
		t.Fatalf("stale accept: %v", err)
	}
	in, err = b.Incoming()
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Accept(in); err != nil {
		t.Fatal(err)
	}
	if b.head() != a.head() || b.approved() != in.Remote {
		t.Fatal("accept did not advance and approve")
	}
	summary, err := b.Summary()
	if err != nil || !summary.Initialized || summary.LastApproved != in.Remote || summary.Incoming != 0 {
		t.Fatalf("summary: %+v %v", summary, err)
	}
}
