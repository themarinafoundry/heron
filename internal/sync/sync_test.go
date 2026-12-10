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
	write(t, a, "settings/app/home/.config/app/prefs.json", `{"apiKey":"sk-live-secret"}`)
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
	write(t, a, "settings/app/home/.config/app/prefs.json", `{"theme":"dark"}`)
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
	write(t, b, "machines/b.txt", "cask local\n")
	if err := b.AutoSync("local"); err != nil {
		t.Fatal(err)
	}
	write(t, a, "machines/a.txt", "cask other\n")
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
		t.Fatal("expected a merge")
	}
	if gitTest(t, "--git-dir", bare, "rev-parse", "main") != a.head() {
		t.Fatal("rebased commit not pushed")
	}
}
func TestConflictAborts(t *testing.T) {
	bare, a, _ := setup(t)
	const prefs = "settings/zed/home/.config/zed/settings.json"
	write(t, a, prefs, `{"theme":"initial"}`)
	if err := a.AutoSync("initial"); err != nil {
		t.Fatal(err)
	}
	b, _ := clone(t, bare)
	write(t, b, prefs, `{"theme":"remote"}`)
	if err := b.AutoSync("remote"); err != nil {
		t.Fatal(err)
	}
	write(t, a, prefs, `{"theme":"local"}`)
	if err := a.AutoSync("local"); err != nil {
		t.Fatal(err)
	}
	head := a.head()
	if err := a.Review(true); err == nil || !strings.Contains(err.Error(), "conflict") || !strings.Contains(err.Error(), prefs) {
		t.Fatalf("expected conflict naming the file: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(a.Paths.Config, prefs)); string(b) != `{"theme":"local"}` {
		t.Fatal("conflict changed the local copy:", string(b))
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
	}{{"email", "settings/x/home/note.txt", "person@example.com", false}, {"oversize", "settings/x/home/large.txt", strings.Repeat("x", 1024*1024+1), false}, {"symlink", "settings/x/home/link", "target", true}} {
		t.Run(tc.name, func(t *testing.T) {
			_, e, _ := setup(t)
			head := e.head()
			if tc.link {
				write(t, e, tc.path+".dir/keep", "")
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
	write(t, a, "settings/zed/home/prefs.json", `{"theme":"light"}`)
	if err := a.AutoSync("initial"); err != nil {
		t.Fatal(err)
	}
	b, out := clone(t, bare)
	write(t, a, "heron.txt", "tap third/party\n")
	write(t, a, "settings/zed/home/prefs.json", `{"theme":"dark"}`)
	write(t, a, "settings/zed/home/init.lua", "print('hello')\n")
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
	write(t, a, "machines/later.txt", "cask later\n")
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

func tracked(t *testing.T, e *Engine) string {
	t.Helper()
	return gitTest(t, "-C", e.Paths.Config, "ls-files")
}

func TestInitCreatesDefaultProfile(t *testing.T) {
	_, e, _ := setup(t)
	if got := tracked(t, e); got != ".gitignore\nprofiles/default.json" {
		t.Fatalf("fresh repository files:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(e.Paths.Config, "heron.json")); !os.IsNotExist(err) {
		t.Fatalf("fresh repository has a legacy profile: %v", err)
	}
	if b := profileReadBundle(t, e, "default"); b.Heron != FileVersion || b.Apps == nil {
		t.Fatalf("invalid default profile: %+v", b)
	}
}

const legacyGitignore = `# heron syncs only heron.json. Everything else in this folder is this Mac's
# expanded copy of it, rebuilt from heron.json after every sync.
/*
!/heron.json
!/profiles/
!/.gitignore
`

// legacyProfileRepo simulates a commit made by heron 0.2.x without running a migration.
func legacyProfileRepo(t *testing.T, e *Engine) {
	t.Helper()
	gitTest(t, "-C", e.Paths.Config, "mv", "profiles/default.json", "heron.json")
	write(t, e, ".gitignore", legacyGitignore)
	gitTest(t, "-C", e.Paths.Config, "add", "-A")
	gitTest(t, "-C", e.Paths.Config, "commit", "-q", "-m", "0.2.x layout")
}

func TestMigratesLegacyDefaultProfile(t *testing.T) {
	for _, active := range []string{"default", "vm"} {
		t.Run(active, func(t *testing.T) {
			_, e, out := setup(t)
			write(t, e, "heron.txt", "cask zed +settings\n")
			write(t, e, "settings/zed/home/.config/zed/settings.json", `{"theme":"dark"}`)
			if err := e.AutoSync("capture"); err != nil {
				t.Fatal(err)
			}
			legacyProfileRepo(t, e)
			gitTest(t, "-C", e.Paths.Config, "push", "-q")
			original := profileReadFile(t, filepath.Join(e.Paths.Config, "heron.json"))
			if active == "vm" {
				if err := e.writeProfile("vm", Bundle{Heron: FileVersion, Apps: []string{"brew jq"}}); err != nil {
					t.Fatal(err)
				}
				if err := e.setProfile("vm"); err != nil {
					t.Fatal(err)
				}
				if err := e.unpack("profile"); err != nil {
					t.Fatal(err)
				}
			}
			out.Reset()
			if err := e.commit("sync"); err != nil {
				t.Fatal(err)
			}
			if got := profileReadFile(t, filepath.Join(e.Paths.Config, "profiles/default.json")); !bytes.Equal(got, original) {
				t.Fatalf("migration changed default profile:\n%s", got)
			}
			wantTracked := ".gitignore\nprofiles/default.json"
			if active == "vm" {
				wantTracked += "\nprofiles/vm.json"
			}
			if got := tracked(t, e); got != wantTracked {
				t.Fatalf("migrated repository files:\n%s", got)
			}
			if _, err := os.Stat(filepath.Join(e.Paths.Config, "heron.json")); !os.IsNotExist(err) {
				t.Fatalf("legacy profile still exists: %v", err)
			}
			if got := profileReadFile(t, filepath.Join(e.Paths.Config, ".gitignore")); string(got) != gitignore {
				t.Fatalf("legacy gitignore was not updated:\n%s", got)
			}
			head := e.head()
			if err := e.commit("again"); err != nil || e.head() != head {
				t.Fatalf("unchanged profile made another commit: %v", err)
			}
			if got := strings.Count(out.String(), "Moving heron.json to profiles/default.json"); got != 1 {
				t.Fatalf("migration message printed %d times:\n%s", got, out)
			}
			if msg := gitTest(t, "-C", e.Paths.Config, "log", "-1", "--format=%s"); !strings.Contains(msg, "move to profiles/default.json") {
				t.Fatal(msg)
			}
		})
	}
}

func TestCloneLegacyDefaultProfile(t *testing.T) {
	bare, a, _ := setup(t)
	write(t, a, "heron.txt", "cask zed\n")
	write(t, a, "settings/zed/home/prefs.json", `{"theme":"dark"}`)
	if err := a.AutoSync("capture"); err != nil {
		t.Fatal(err)
	}
	legacyProfileRepo(t, a)
	gitTest(t, "-C", a.Paths.Config, "push", "-q")
	b, _ := clone(t, bare)
	if got := string(profileReadFile(t, filepath.Join(b.Paths.Config, "heron.txt"))); got != "cask zed\n" {
		t.Fatalf("legacy clone apps: %q", got)
	}
	if got := string(profileReadFile(t, filepath.Join(b.Paths.Config, "settings/zed/home/prefs.json"))); got != `{"theme":"dark"}` {
		t.Fatalf("legacy clone settings: %q", got)
	}
	if got := tracked(t, b); got != ".gitignore\nheron.json" {
		t.Fatalf("clone migrated before committing:\n%s", got)
	}
	if err := b.commit("sync"); err != nil {
		t.Fatal(err)
	}
	if got := tracked(t, b); got != ".gitignore\nprofiles/default.json" {
		t.Fatalf("clone was not migrated:\n%s", got)
	}
}

func TestRepoTracksOnlyProfileJSON(t *testing.T) {
	bare, a, _ := setup(t)
	write(t, a, "heron.txt", "cask zed +settings\n")
	write(t, a, "settings/zed/home/.config/zed/settings.json", `{"theme":"dark"}`)
	if err := a.AutoSync("capture"); err != nil {
		t.Fatal(err)
	}
	if got := tracked(t, a); got != ".gitignore\nprofiles/default.json" {
		t.Fatalf("tracked files:\n%s", got)
	}
	data := gitTest(t, "--git-dir", bare, "show", "main:profiles/default.json")
	if !strings.Contains(data, `"path": "~/.config/zed/settings.json"`) || strings.Contains(data, `"exported"`) {
		t.Fatal(data)
	}
	// A clone rebuilds the folder from profiles/default.json.
	b, _ := clone(t, bare)
	got, err := os.ReadFile(filepath.Join(b.Paths.Config, "settings/zed/home/.config/zed/settings.json"))
	if err != nil || string(got) != `{"theme":"dark"}` {
		t.Fatal("clone did not unpack:", string(got), err)
	}
	if got, _ := os.ReadFile(filepath.Join(b.Paths.Config, "heron.txt")); string(got) != "cask zed +settings\n" {
		t.Fatal(string(got))
	}
	// An unchanged folder packs to an identical file, so nothing is committed.
	head := a.head()
	if err := a.AutoSync("again"); err != nil || a.head() != head {
		t.Fatal("unchanged folder made a commit", err)
	}
}

func TestListsMergeAcrossMacs(t *testing.T) {
	bare, a, _ := setup(t)
	write(t, a, "heron.txt", "cask zed\n")
	if err := a.AutoSync("initial"); err != nil {
		t.Fatal(err)
	}
	b, _ := clone(t, bare)
	write(t, b, "heron.txt", "cask zed\ncask ghostty\n")
	write(t, b, "settings/ghostty/home/.config/ghostty/config", "theme = dark\n")
	if err := b.AutoSync("b"); err != nil {
		t.Fatal(err)
	}
	write(t, a, "heron.txt", "cask zed\nbrew antidote\n")
	if err := a.AutoSync("a"); err != nil {
		t.Fatal(err)
	}
	if err := a.Review(true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(a.Paths.Config, "heron.txt"))
	if string(got) != "cask zed\nbrew antidote\ncask ghostty\n" {
		t.Fatalf("merged list:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(a.Paths.Config, "settings/ghostty/home/.config/ghostty/config")); err != nil {
		t.Fatal("incoming settings not unpacked")
	}
	if gitTest(t, "--git-dir", bare, "rev-parse", "main") != a.head() {
		t.Fatal("merge not pushed")
	}
	// The other Mac then gets the merged list.
	if err := b.Review(true); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(b.Paths.Config, "heron.txt"))
	if string(got) != "cask zed\nbrew antidote\ncask ghostty\n" {
		t.Fatalf("other Mac:\n%s", got)
	}
}

func TestMigratesFolderRepository(t *testing.T) {
	_, a, _ := setup(t)
	// A repository made by an older heron tracks the folder itself.
	write(t, a, "heron.txt", "cask zed\n")
	write(t, a, "settings/zed/home/.config/zed/settings.json", `{"theme":"dark"}`)
	write(t, a, ".gitignore", ".DS_Store\n")
	os.Remove(filepath.Join(a.Paths.Config, "profiles/default.json"))
	gitTest(t, "-C", a.Paths.Config, "rm", "-q", "--cached", "--ignore-unmatch", "profiles/default.json")
	gitTest(t, "-C", a.Paths.Config, "add", "-A")
	gitTest(t, "-C", a.Paths.Config, "commit", "-q", "-m", "old layout")
	if !strings.Contains(tracked(t, a), "settings/zed/") {
		t.Fatal("setup did not track the folder")
	}
	oldFiles, err := a.filesAt(a.head())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AutoSync("anything"); err != nil {
		t.Fatal(err)
	}
	if got := tracked(t, a); got != ".gitignore\nprofiles/default.json" {
		t.Fatalf("not migrated:\n%s", got)
	}
	if msg := gitTest(t, "-C", a.Paths.Config, "log", "-1", "--format=%s"); !strings.Contains(msg, "move to profiles/default.json") {
		t.Fatal(msg)
	}
	newFiles, err := a.filesAt(a.head())
	if err != nil {
		t.Fatal(err)
	}
	added, changed, removed := changes(oldFiles, newFiles)
	if len(added)+len(changed)+len(removed) != 0 {
		t.Fatalf("folder migration changed contents: added %v, changed %v, removed %v", added, changed, removed)
	}
	if _, err := os.Stat(filepath.Join(a.Paths.Config, "heron.json")); !os.IsNotExist(err) {
		t.Fatalf("folder migration created legacy profile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a.Paths.Config, "settings/zed/home/.config/zed/settings.json")); err != nil {
		t.Fatal("migration removed the local copy")
	}
}

func TestSyncCommandConvertsAndPushes(t *testing.T) {
	bare, a, out := setup(t)
	write(t, a, "heron.txt", "cask zed\n")
	write(t, a, "settings/zed/home/.config/zed/settings.json", `{"theme":"dark"}`)
	write(t, a, ".gitignore", ".DS_Store\n")
	os.Remove(filepath.Join(a.Paths.Config, "profiles/default.json"))
	gitTest(t, "-C", a.Paths.Config, "rm", "-q", "--cached", "--ignore-unmatch", "profiles/default.json")
	gitTest(t, "-C", a.Paths.Config, "add", "-A")
	gitTest(t, "-C", a.Paths.Config, "commit", "-q", "-m", "old layout")
	gitTest(t, "-C", a.Paths.Config, "push", "-q", "origin", "main")
	if err := a.save(a.head()); err != nil {
		t.Fatal(err)
	}
	// heron sync on its own, with nothing else changed, converts and pushes.
	if err := a.Status(); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, "--git-dir", bare, "ls-tree", "-r", "--name-only", "main"); got != ".gitignore\nprofiles/default.json" {
		t.Fatalf("remote files:\n%s", got)
	}
	if !strings.Contains(out.String(), "Converting the repository to profiles/default.json") {
		t.Fatal(out.String())
	}
}

func TestGitHint(t *testing.T) {
	for msg, want := range map[string]string{
		"git@github.com: Permission denied (publickey).":                         "HTTPS address",
		"Host key verification failed.":                                          "ssh -T git@github.com",
		"remote: Repository not found.":                                          "gh auth setup-git",
		"fatal: could not read Username for 'https://github.com'":                "gh auth login",
		"fatal: unable to access 'https://github.com/x': Could not resolve host": "internet connection",
		"something else": "",
	} {
		got := gitHint(fmt.Errorf("%s", msg))
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: hint %q, want it to mention %q", msg, got, want)
		}
	}
}
