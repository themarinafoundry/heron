package sync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareExpandedWorkingFiles(t *testing.T) {
	bare, a, _ := setup(t)
	write(t, a, "heron.txt", "cask shared\n")
	write(t, a, "settings/app/home/.config/app/prefs.json", "{\n  \"theme\": \"old\"\n}\n")
	if err := a.Push(); err != nil {
		t.Fatal(err)
	}
	b, _ := clone(t, bare)
	write(t, a, "heron.txt", "cask shared\ncask remote\n")
	write(t, a, "settings/app/home/.config/app/prefs.json", "{\n  \"theme\": \"remote\"\n}\n")
	if err := a.Push(); err != nil {
		t.Fatal(err)
	}
	// A different host's normal heron commit subject supplies the incoming host name.
	gitTest(t, "-C", a.Paths.Config, "commit", "--amend", "-m", "heron: capture (office-mac)")
	gitTest(t, "-C", a.Paths.Config, "push", "--force", "origin", "main")
	write(t, b, "heron.txt", "cask shared\ncask local\n")
	if err := b.commit("local"); err != nil {
		t.Fatal(err)
	}
	write(t, b, "heron.txt", "cask shared\ncask local\ncask uncommitted\n")
	before := b.head()
	packedBefore, err := os.ReadFile(filepath.Join(b.Paths.Config, b.activeFile()))
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.Compare()
	if err != nil {
		t.Fatal(err)
	}
	if !c.Initialized || c.Unpushed != 1 || c.Incoming != 1 || strings.Join(c.Hosts, ",") != "office-mac" {
		t.Fatalf("%+v", c)
	}
	var text strings.Builder
	for _, f := range c.Files {
		text.WriteString(f.Path + "\n" + strings.Join(f.Lines, "\n") + "\n")
	}
	for _, want := range []string{"heron.txt", "+ cask local", "+ cask uncommitted", "- cask remote", `-   "theme": "remote"`, `+   "theme": "old"`} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("missing %q: %s", want, text.String())
		}
	}
	packedAfter, _ := os.ReadFile(filepath.Join(b.Paths.Config, b.activeFile()))
	if before != b.head() || string(packedBefore) != string(packedAfter) || gitTest(t, "-C", b.Paths.Config, "diff", "--cached", "--name-only") != "" {
		t.Fatal("Compare changed local repository")
	}
}

func TestCompareOtherWorkingProfiles(t *testing.T) {
	_, e, _ := setup(t)
	if err := e.writeProfile("vm", Bundle{Heron: FileVersion, Apps: []string{"brew remote"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.Push(); err != nil {
		t.Fatal(err)
	}
	if err := e.writeProfile("vm", Bundle{Heron: FileVersion, Apps: []string{"brew local"}}); err != nil {
		t.Fatal(err)
	}
	c, err := e.Compare()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Files) != 1 || c.Files[0].Profile != "vm" || c.Files[0].Path != "heron.txt" || strings.Join(c.Files[0].Lines, "\n") != "- brew remote\n+ brew local" {
		t.Fatalf("%+v", c)
	}
	if err := os.Remove(filepath.Join(e.Paths.Config, profilePath("vm"))); err != nil {
		t.Fatal(err)
	}
	c, err = e.Compare()
	if err != nil || len(c.Files) != 1 || c.Files[0].Profile != "vm" || strings.Join(c.Files[0].Lines, "\n") != "- brew remote" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestPushRefusesBehindWithoutCommitting(t *testing.T) {
	bare, a, _ := setup(t)
	b, _ := clone(t, bare)
	write(t, a, "heron.txt", "cask remote\n")
	if err := a.Push(); err != nil {
		t.Fatal(err)
	}
	write(t, b, "heron.txt", "cask local\n")
	before := b.head()
	err := b.Push()
	if err == nil || err.Error() != "GitHub has changes from another Mac; Pull first" {
		t.Fatal(err)
	}
	if b.head() != before {
		t.Fatal("refused Push committed changes")
	}
	if gitTest(t, "--git-dir", bare, "rev-parse", "main") != a.head() {
		t.Fatal("changed remote")
	}
}

func TestPullFastForwardAndMerge(t *testing.T) {
	for _, merge := range []bool{false, true} {
		t.Run(map[bool]string{false: "fast-forward", true: "merge"}[merge], func(t *testing.T) {
			bare, a, _ := setup(t)
			b, _ := clone(t, bare)
			write(t, a, "heron.txt", "cask remote\n")
			if err := a.Push(); err != nil {
				t.Fatal(err)
			}
			if merge {
				write(t, b, "heron.txt", "cask local\n")
			}
			in, err := b.Pull()
			if err != nil || in.Count != 1 {
				t.Fatal(in, err)
			}
			data, err := os.ReadFile(filepath.Join(b.Paths.Config, "heron.txt"))
			if err != nil || !strings.Contains(string(data), "cask remote") || merge && !strings.Contains(string(data), "cask local") {
				t.Fatal(string(data), err)
			}
			if !merge && b.head() != a.head() {
				t.Fatal("did not fast-forward")
			}
			if merge && len(strings.Fields(gitTest(t, "-C", b.Paths.Config, "rev-list", "--parents", "-n", "1", "HEAD"))) != 3 {
				t.Fatal("expected merge parents")
			}
			c, err := b.Compare()
			if err != nil || c.Incoming != 0 || c.Unpushed != 0 || len(c.Files) != 0 {
				t.Fatalf("%+v %v", c, err)
			}
			in, err = b.Pull()
			if err != nil || in.Count != 0 {
				t.Fatal(in, err)
			}
		})
	}
}

func TestCompareUninitializedAndFetchHint(t *testing.T) {
	_, e, _ := setup(t)
	gitTest(t, "-C", e.Paths.Config, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	_, err := e.Compare()
	if err == nil || !strings.Contains(err.Error(), "Check the address") {
		t.Fatal(err)
	}
	gitTest(t, "-C", e.Paths.Config, "remote", "remove", "origin")
	c, err := e.Compare()
	if err != nil || c.Initialized {
		t.Fatal(c, err)
	}
}
