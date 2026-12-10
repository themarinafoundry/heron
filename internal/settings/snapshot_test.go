package settings

import (
	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"howett.net/plist"
)

type captureRunner struct{}

func (captureRunner) Run(name string, args ...string) ([]byte, error) {
	switch name {
	case "defaults":
		return plist.Marshal(map[string]any{"theme": "dark", "skip": "hide", "apiKey": "secret"}, plist.XMLFormat)
	case "sqlite3":
		if strings.HasPrefix(args[len(args)-1], "pragma") {
			return []byte(`[{"name":"theme"},{"name":"skip"},{"name":"apiKey"}]`), nil
		}
		return []byte(`[{"theme":"dark","skip":"hide","apiKey":"secret"}]`), nil
	}
	return []byte("b\na\n"), nil
}
func (captureRunner) Interactive(string, ...string) error { return nil }
func TestSnapshotFilteringAndStale(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol, Runner: captureRunner{}}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("prefs.json", "{\n // keep comment\n \"theme\": \"dark\", \"skip\": \"hide\", \"apiKey\": \"secret\"\n}\n")
	write("config", "# comment\ntheme = dark\nskip = hide\napiKey = secret\n")
	write("db", "")
	r := recipes.Recipe{Cask: "ghostty", Files: []recipes.File{{Path: "~/prefs.json"}, {Path: "~/config"}}, Defaults: []recipes.Defaults{{Domain: "test.domain", Include: []string{"*"}}}, SQLite: []recipes.SQLite{{Path: "~/db", Table: "prefs", Where: "1", Columns: []string{"theme", "skip", "apiKey"}}}}
	dir := filepath.Join(config, "settings", "ghostty")
	ex := map[string]bool{}
	for _, x := range []struct{ s, k string }{{"~/prefs.json", "skip"}, {"~/config", "skip[0]"}, {"test.domain", "skip"}, {"~/db", "skip"}} {
		ex[ExclusionID(x.s, x.k)] = true
	}
	if err := WriteExclusions(filepath.Join(dir, "exclude.txt"), ex); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(filepath.Join(dir, "exclude.txt"))
	snap, _, err := e.Snapshot(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"home/prefs.json", "home/config", "defaults/test.domain.plist", "sqlite/db.json"} {
		b, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "secret") || strings.Contains(string(b), "hide") || !strings.Contains(string(b), "dark") {
			t.Fatalf("%s: %s", path, b)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "home/prefs.json"))
	if strings.Contains(string(b), "comment") {
		t.Fatal("filtered JSON must be rebuilt")
	}
	b, _ = os.ReadFile(filepath.Join(dir, "home/config"))
	if !strings.Contains(string(b), "# comment") {
		t.Fatal("lost comment")
	}
	ex[ExclusionID("~/prefs.json", "theme")] = true
	if err = WriteExclusions(filepath.Join(dir, "exclude.txt"), ex); err != nil {
		t.Fatal(err)
	}
	original, _ = os.ReadFile(filepath.Join(dir, "exclude.txt"))
	snap, _, err = e.Snapshot(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "home/prefs.json")); !os.IsNotExist(err) {
		t.Fatal("stale file remains")
	}
	b, _ = os.ReadFile(filepath.Join(dir, "exclude.txt"))
	if string(b) != string(original) {
		t.Fatal("exclusions changed")
	}
}
func TestJSONCVerbatimAndDiff(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol}
	data := "{\n // comment\n \"theme\": \"dark\", \"local\": 1\n}\n"
	os.WriteFile(filepath.Join(home, "a.json"), []byte(data), 0600)
	r := recipes.Recipe{Cask: "app", Files: []recipes.File{{Path: "~/a.json"}}}
	snap, _, err := e.Snapshot(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(snap.Sections[0].Data) != data {
		t.Fatal("JSONC changed")
	}
	dir := filepath.Join(config, "settings", "app")
	if err = WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "home/a.json"), []byte(`{"theme":"light","repo":2,"apiKey":"secret"}`), 0644)
	diffs, err := e.Diff(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 1 || diffs[0].Warning == "" {
		t.Fatalf("%+v", diffs)
	}
	got := map[string]Change{}
	for _, c := range diffs[0].Changes {
		got[c.Key] = c
	}
	if got["theme"].Kind != '~' || got["local"].Kind != '-' || got["repo"].Kind != '+' || got["apiKey"].Repo != "[masked]" {
		t.Fatalf("%+v", got)
	}
}

func TestSnapshotWarnsAboutFileWithSecret(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol, Runner: captureRunner{}}
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("export PATH=$HOME/bin:$PATH\nexport ANTHROPIC_API_KEY=sk-ant-api03-abcdefghijklmnopqrstuvwxyz\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := recipes.Recipe{Cask: "zsh", System: true, Files: []recipes.File{{Path: "~/.zshrc"}}}
	snap, warnings, err := e.Snapshot(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range snap.Sections {
		if len(s.Data) > 0 {
			t.Fatalf("saved %s", s.Source)
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "~/.zshrc not saved") || !strings.Contains(warnings[0], "Anthropic key") || strings.Contains(warnings[0], "sk-ant") {
		t.Fatalf("warnings %q", warnings)
	}
}

// A Mac without a file must not wipe the copy another Mac saved.
func TestSnapshotKeepsSavedFileThisMacLacks(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol, Runner: captureRunner{}}
	r := recipes.Recipe{Cask: "zsh", System: true, Files: []recipes.File{{Path: "~/.zshrc", Optional: true}, {Path: "~/.p10k.zsh", Optional: true}}}
	dir := filepath.Join(config, "settings", "zsh")
	saved := filepath.Join(dir, "home", ".zshrc")
	if err := os.MkdirAll(filepath.Dir(saved), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saved, []byte("antidote load\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".p10k.zsh"), []byte("typeset -g X=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	snap, _, err := e.Snapshot(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(saved); err != nil || string(b) != "antidote load\n" {
		t.Fatalf("saved .zshrc lost: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "home", ".p10k.zsh")); err != nil {
		t.Fatal("the file this Mac has was not saved:", err)
	}
}
