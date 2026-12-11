package sync

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// answer sets what the next questions read.
func answer(e *Engine, s string) {
	e.In, e.reader = strings.NewReader(s), nil
}

func putProfile(t *testing.T, e *Engine, name string, apps []string, settings map[string][]BundleEntry) {
	t.Helper()
	if err := e.writeProfile(name, Bundle{Heron: FileVersion, Apps: apps, Settings: settings}); err != nil {
		t.Fatal(err)
	}
}

func zshrc(body string) map[string][]BundleEntry {
	return map[string][]BundleEntry{"zsh": {{Kind: "file", Path: "~/.zshrc", Content: body}}}
}

func remoteMain(t *testing.T, bare string) string {
	return gitTest(t, "--git-dir", bare, "rev-parse", "main")
}

func TestPushAsksBeforeOverwriting(t *testing.T) {
	bare, a, out := setup(t)
	putProfile(t, a, "default", []string{"cask zed"}, zshrc("alias ll='ls -l'\n"))
	before := remoteMain(t, bare)
	answer(a, "n\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	if remoteMain(t, bare) != before {
		t.Fatal("pushed after no")
	}
	for _, want := range []string{"Pushing overwrites these profiles on GitHub:", "Profile default (new)", "+ cask zed", "+ zsh settings", "+ ~/.zshrc", "Nothing pushed."} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	out.Reset()
	answer(a, "y\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	if remoteMain(t, bare) != a.head() {
		t.Fatal("not pushed")
	}
	out.Reset()
	if err := a.Push(false); err != nil || !strings.Contains(out.String(), "Nothing to push") {
		t.Fatalf("second push: %v %s", err, out)
	}
}

func TestPullListsChangesAndUpdatesProfiles(t *testing.T) {
	bare, a, _ := setup(t)
	b, bout := clone(t, bare)
	putProfile(t, a, "vm", []string{"brew go"}, zshrc("export EDITOR=vim\n"))
	answer(a, "y\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	answer(b, "n\n")
	if err := b.Pull(false); err != nil {
		t.Fatal(err)
	}
	if err := b.HasProfile("vm"); err == nil {
		t.Fatal("pulled after no")
	}
	bout.Reset()
	answer(b, "y\n")
	if err := b.Pull(false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Changes on GitHub:", "Profile vm (new)", "+ brew go", "Updated 1 profile: vm", "heron land vm"} {
		if !strings.Contains(bout.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, bout)
		}
	}
	if err := b.HasProfile("vm"); err != nil {
		t.Fatal(err)
	}
	// The receiving Mac edits a profile; the sender sees the settings change when it pulls.
	putProfile(t, b, "vm", []string{"brew go"}, zshrc("export EDITOR=nvim\n"))
	answer(b, "y\n")
	if err := b.Push(false); err != nil {
		t.Fatal(err)
	}
	_, aout := a, new(strings.Builder)
	a.Out = aout
	answer(a, "y\n")
	if err := a.Pull(false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"~ zsh settings", "~ ~/.zshrc", "- export EDITOR=vim", "+ export EDITOR=nvim"} {
		if !strings.Contains(aout.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, aout)
		}
	}
}

func TestPushKeepsGitHubChangesAndThisMacWins(t *testing.T) {
	bare, a, _ := setup(t)
	putProfile(t, a, "vm", []string{"brew go"}, zshrc("one\n"))
	answer(a, "y\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	b, _ := clone(t, bare)
	// Both Macs change the same profile: different app lines, and the same file.
	putProfile(t, b, "vm", []string{"brew go", "brew jq"}, zshrc("from b\n"))
	answer(b, "y\n")
	if err := b.Push(false); err != nil {
		t.Fatal(err)
	}
	putProfile(t, a, "vm", []string{"brew go", "cask zed"}, zshrc("from a\n"))
	answer(a, "y\ny\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	if remoteMain(t, bare) != a.head() {
		t.Fatal("not pushed")
	}
	got, err := a.readProfile("vm")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Apps, []string{"brew go", "cask zed", "brew jq"}) {
		t.Fatalf("apps %q", got.Apps)
	}
	if c := got.Settings["zsh"][0].Content; c != "from a\n" {
		t.Fatalf("zshrc %q, want this Mac's", c)
	}
}

func TestPushDeclinedAfterMergeLeavesThisMacAsItWas(t *testing.T) {
	bare, a, _ := setup(t)
	b, _ := clone(t, bare)
	putProfile(t, b, "vm", []string{"brew jq"}, nil)
	answer(b, "y\n")
	if err := b.Push(false); err != nil {
		t.Fatal(err)
	}
	putProfile(t, a, "work", []string{"cask zed"}, nil)
	if err := a.SaveLocal("edit"); err != nil {
		t.Fatal(err)
	}
	head := a.head()
	answer(a, "y\nn\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	if a.head() != head {
		t.Fatal("declined push kept the merge")
	}
	if err := a.HasProfile("vm"); err == nil {
		t.Fatal("GitHub's profile stayed after declining")
	}
}

func TestPullAsksAboutConflicts(t *testing.T) {
	for _, tc := range []struct{ answer, want string }{{"y\ny\n", "from b\n"}, {"y\nn\n", "from a\n"}} {
		bare, a, _ := setup(t)
		putProfile(t, a, "vm", []string{"brew go"}, zshrc("one\n"))
		answer(a, "y\n")
		if err := a.Push(false); err != nil {
			t.Fatal(err)
		}
		b, _ := clone(t, bare)
		putProfile(t, b, "vm", []string{"brew go"}, zshrc("from b\n"))
		answer(b, "y\n")
		if err := b.Push(false); err != nil {
			t.Fatal(err)
		}
		putProfile(t, a, "vm", []string{"brew go"}, zshrc("from a\n"))
		answer(a, tc.answer)
		if err := a.Pull(false); err != nil {
			t.Fatal(err)
		}
		got, _ := a.readProfile("vm")
		if c := got.Settings["zsh"][0].Content; c != tc.want {
			t.Fatalf("answer %q: zshrc %q want %q", tc.answer, c, tc.want)
		}
	}
}

func TestSaveRefusesSecrets(t *testing.T) {
	_, e, _ := setup(t)
	head := e.head()
	data := `{"heron":1,"apps":[],"settings":{"zsh":[{"kind":"file","path":"~/.zshrc","content":"export OPENAI_API_KEY=sk-abcdefghijklmnopqrstuvwxyz012345\n"}]}}` + "\n"
	write(t, e, "profiles/default.json", data)
	if err := e.SaveLocal("test"); err == nil {
		t.Fatal("secret committed")
	}
	if e.head() != head {
		t.Fatal("HEAD changed")
	}
}

func TestMigrateFolderMovesWorkingCopyIntoProfile(t *testing.T) {
	_, a, _ := setup(t)
	putProfile(t, a, "vm", []string{"brew go"}, nil)
	if err := a.SetLanded("vm"); err != nil {
		t.Fatal(err)
	}
	write(t, a, "heron.txt", "brew go\ncask zed\n")
	write(t, a, "settings/zsh/home/.zshrc", "alias g=git\n")
	e, err := New(a.Paths, a.Runner, a.Out, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.readProfile("vm")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Apps, []string{"brew go", "cask zed"}) || got.Settings["zsh"][0].Content != "alias g=git\n" {
		t.Fatalf("profile %+v", got)
	}
	for _, n := range []string{"heron.txt", "settings"} {
		if _, err := os.Stat(filepath.Join(a.Paths.Config, n)); !os.IsNotExist(err) {
			t.Fatalf("%s still in the folder", n)
		}
	}
	backups, _ := filepath.Glob(filepath.Join(a.Paths.State, "backups", "folder-*", "heron.txt"))
	if len(backups) != 1 {
		t.Fatal("no backup", backups)
	}
}

func TestCloneKeepsThisMacsProfiles(t *testing.T) {
	bare, a, _ := setup(t)
	putProfile(t, a, "default", []string{"cask zed"}, nil)
	answer(a, "y\n")
	if err := a.Push(false); err != nil {
		t.Fatal(err)
	}
	b, _ := fileEngine(t, "")
	b.Paths.State = t.TempDir()
	putProfile(t, b, "vm", []string{"brew go"}, nil)
	putProfile(t, b, "default", []string{"cask other"}, nil)
	if err := b.Init(bare, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := b.HasProfile("vm"); err != nil {
		t.Fatal("this Mac's profile was lost:", err)
	}
	got, _ := b.readProfile("default")
	if !reflect.DeepEqual(got.Apps, []string{"cask zed"}) {
		t.Fatalf("default %q, want GitHub's", got.Apps)
	}
	if !strings.Contains(gitTest(t, "-C", b.Paths.Config, "ls-files"), "profiles/vm.json") {
		t.Fatal("vm not committed")
	}
}

func TestCheckoutCheckin(t *testing.T) {
	e, _ := fileEngine(t, "")
	putProfile(t, e, "vm", []string{"brew go"}, zshrc("a\n"))
	dir, err := e.Checkout("vm", false)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	writeTree(t, dir, map[string]string{"heron.txt": "brew go\ncask zed\n", "settings/zsh/home/.zshrc": "b\n"})
	if err = e.Checkin("vm", dir); err != nil {
		t.Fatal(err)
	}
	got, _ := e.readProfile("vm")
	if !reflect.DeepEqual(got.Apps, []string{"brew go", "cask zed"}) || got.Settings["zsh"][0].Content != "b\n" {
		t.Fatalf("%+v", got)
	}
	if _, err = e.Checkout("nope", false); err == nil || !strings.Contains(err.Error(), `no profile "nope". Profiles: vm`) {
		t.Fatal(err)
	}
	empty, err := e.Checkout("new", true)
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(empty)
}

func TestDescribeProfile(t *testing.T) {
	old := map[string][]byte{
		"heron.txt":                     []byte("brew go\ncask orca\n"),
		"settings/zsh/home/.zshrc":      []byte("a\nb\n"),
		"settings/rex/defaults/x.plist": []byte(`<?xml version="1.0"?><plist version="1.0"><dict><key>k</key><string>1</string></dict></plist>`),
	}
	cur := map[string][]byte{
		"heron.txt":                     []byte("brew go\ncask zed\ntap someone/tools\n"),
		"settings/zsh/home/.zshrc":      []byte("a\nc\n"),
		"settings/rex/defaults/x.plist": []byte(`<?xml version="1.0"?><plist version="1.0"><dict><key>k</key><string>2</string></dict></plist>`),
		"settings/git/home/.gitconfig":  []byte("[core]\n"),
	}
	got := DescribeProfile(old, cur)
	want := []string{
		"- cask orca", "+ cask zed", "+ tap someone/tools (third-party tap)",
		"+ git settings", "    + ~/.gitconfig",
		"~ rex settings", "    ~ preferences x", `        ~ k: "1" → "2"`,
		"~ zsh settings", "    ~ ~/.zshrc", "        - b", "        + c",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
