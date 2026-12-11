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

type restoreRunner struct {
	calls    []string
	imported []byte
}

func (r *restoreRunner) Run(name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if name == "defaults" && args[0] == "export" {
		return plist.Marshal(map[string]any{"local": "keep", "theme": "old"}, plist.XMLFormat)
	}
	if name == "defaults" && args[0] == "import" {
		r.imported, _ = os.ReadFile(args[2])
		return nil, nil
	}
	if name == "sqlite3" && args[0] == "-readonly" {
		return []byte(`[{"theme":"old"}]`), nil
	}
	return nil, nil
}
func (*restoreRunner) Interactive(string, ...string) error { return nil }
func writeTest(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func TestRestoreMergeBackupAndSymlink(t *testing.T) {
	home, config, state := t.TempDir(), t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol}
	r := recipes.Recipe{Cask: "test", Files: []recipes.File{{Path: "~/prefs.json"}}}
	original := "{\n // keep this comment\n \"theme\":\"old\", \"local\":true, \"skip\":\"local\", \"apiKey\":\"local\"\n}\n"
	writeTest(t, filepath.Join(home, "target"), original)
	if err := os.Symlink("target", filepath.Join(home, "prefs.json")); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(config, "settings/test")
	writeTest(t, filepath.Join(base, "home/prefs.json"), `{"theme":"new","skip":"repo","apiKey":"secret","nested":{"enabled":true}}`)
	if err := WriteExclusions(filepath.Join(base, "exclude.txt"), map[string]bool{ExclusionID("~/prefs.json", "skip"): true}); err != nil {
		t.Fatal(err)
	}
	plan, err := e.PlanRestore(r)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := e.ApplyRestore(r, state, plan, func(path string) {
		b, _ := os.ReadFile(filepath.Join(path, "home/prefs.json"))
		if string(b) != original {
			t.Fatal("backup not ready")
		}
		b, _ = os.ReadFile(filepath.Join(home, "target"))
		if string(b) != original {
			t.Fatal("write preceded backup")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = backup
	st, _ := os.Lstat(filepath.Join(home, "prefs.json"))
	if st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced")
	}
	b, _ := os.ReadFile(filepath.Join(home, "target"))
	for _, want := range []string{"// keep this comment", `"new"`, `"local":true`, `"skip":"local"`, `"apiKey":"local"`, `"enabled"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q in %s", want, b)
		}
	}
}
func TestRestoreGhostty(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol}
	r := recipes.Recipe{Cask: "ghostty", Files: []recipes.File{{Path: "~/config"}}}
	writeTest(t, filepath.Join(home, "config"), "# comment\nkeybind = old1\nkeybind = old2\nfont = local\n")
	writeTest(t, filepath.Join(config, "settings/ghostty/home/config"), "keybind = new1\nkeybind = new2\n")
	plan, err := e.PlanRestore(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 {
		t.Fatal(plan)
	}
	s := string(plan.Actions[0].After)
	for _, w := range []string{"# comment", "keybind = new1", "keybind = new2", "font = local"} {
		if !strings.Contains(s, w) {
			t.Fatal(s)
		}
	}
	if strings.Contains(s, "old") {
		t.Fatal(s)
	}
}
func TestRestoreDefaultsSQLite(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	runner := &restoreRunner{}
	e := Engine{Home: home, Config: config, Policy: pol, Runner: runner}
	r := recipes.Recipe{Cask: "test", Defaults: []recipes.Defaults{{Domain: "test.domain", Include: []string{"*"}}}, SQLite: []recipes.SQLite{{Path: "~/db", Table: "settings", Where: "id=1", Columns: []string{"theme"}}}}
	p, _ := plist.Marshal(map[string]any{"theme": "new"}, plist.XMLFormat)
	writeTest(t, filepath.Join(config, "settings/test/defaults/test.domain.plist"), string(p))
	writeTest(t, filepath.Join(home, "db"), "db content")
	writeTest(t, filepath.Join(config, "settings/test/sqlite/db.json"), `{"theme":"O'Reilly","extra":"ignored"}`)
	plan, err := e.PlanRestore(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.ApplyRestore(r, t.TempDir(), plan, nil); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if _, err = plist.Unmarshal(runner.imported, &m); err != nil {
		t.Fatal(err)
	}
	if m["local"] != "keep" || m["theme"] != "new" {
		t.Fatal(m)
	}
	joined := strings.Join(runner.calls, "\n")
	if !strings.Contains(joined, `"theme"='O''Reilly'`) || strings.Contains(joined, "extra") {
		t.Fatal(joined)
	}
}

func TestCustomCaptureRestoreRoundTrip(t *testing.T) {
	home, config, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	writeTest(t, filepath.Join(config, "app-settings.toml"), "[[app]]\nname='My Tool'\nlocations=['~/prefs.json','~/config.txt']\n")
	writeTest(t, filepath.Join(home, "prefs.json"), `{"theme":"dark","skip":"excluded","apiKey":"secret"}`)
	writeTest(t, filepath.Join(home, "config.txt"), "font = serif\n")
	all, err := recipes.Load(config)
	if err != nil {
		t.Fatal(err)
	}
	r := all[len(all)-1]
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol}
	if !e.Installed(r) {
		t.Fatal("custom app not installed")
	}
	dir := filepath.Join(config, "settings/my-tool")
	if err = WriteExclusions(filepath.Join(dir, "exclude.txt"), map[string]bool{ExclusionID("~/prefs.json", "skip"): true}); err != nil {
		t.Fatal(err)
	}
	snap, _, err := e.Snapshot(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "home/prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret") || strings.Contains(string(data), "excluded") {
		t.Fatal(string(data))
	}
	writeTest(t, filepath.Join(home, "prefs.json"), `{"theme":"light","skip":"local","apiKey":"local"}`)
	writeTest(t, filepath.Join(home, "config.txt"), "font = sans\n")
	plan, err := e.PlanRestore(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.ApplyRestore(r, state, plan, nil); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(home, "prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"dark", "local"} {
		if !strings.Contains(string(data), v) {
			t.Fatal(string(data))
		}
	}
	data, err = os.ReadFile(filepath.Join(home, "config.txt"))
	if err != nil || !strings.Contains(string(data), "serif") {
		t.Fatalf("%s %v", data, err)
	}
}

// Restoring preferences that already match changes nothing, so land doesn't offer it again.
func TestRestoreDefaultsUnchangedIsNoAction(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol, Runner: &restoreRunner{}}
	r := recipes.Recipe{Cask: "test", Defaults: []recipes.Defaults{{Domain: "test.domain", Include: []string{"*"}}}}
	p, _ := plist.Marshal(map[string]any{"theme": "old"}, plist.XMLFormat)
	writeTest(t, filepath.Join(config, "settings/test/defaults/test.domain.plist"), string(p))
	plan, err := e.PlanRestore(r)
	if err != nil || len(plan.Actions) != 0 {
		t.Fatal(plan.Actions, err)
	}
}

// ~/.p10k.zsh is saved without its comment lines, whose example values look like secrets,
// and restoring it over a copy that differs only in comments changes nothing.
func TestStripCommentsCaptureRestore(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	pol, _ := policy.New(home)
	e := Engine{Home: home, Config: config, Policy: pol, Runner: &restoreRunner{}}
	r := recipes.Recipe{Cask: "zsh", Name: "Zsh", System: true, Files: []recipes.File{{Path: "~/.p10k.zsh", Optional: true, StripComments: true}}}
	body := "# Example: service-account@project.iam.gserviceaccount.com\n#   - P9K_KUBECONTEXT_CLOUD_ACCOUNT=123456789012\n  typeset -g POWERLEVEL9K_MODE=ascii\n"
	writeTest(t, filepath.Join(home, ".p10k.zsh"), body)
	if s, err := e.FileSecrets(r); err != nil || len(s) != 0 {
		t.Fatal(s, err)
	}
	snap, warnings, err := e.Snapshot(r)
	if err != nil || len(warnings) != 0 {
		t.Fatal(warnings, err)
	}
	dir := filepath.Join(config, "settings", "zsh")
	if err = WriteSnapshot(dir, snap); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(filepath.Join(dir, "home", ".p10k.zsh"))
	if string(saved) != "  typeset -g POWERLEVEL9K_MODE=ascii\n" {
		t.Fatalf("saved %q", saved)
	}
	if plan, err := e.PlanRestore(r); err != nil || len(plan.Actions) != 0 {
		t.Fatal("restore over the commented original", plan.Actions, err)
	}
	// Another Mac with a different prompt gets the saved one.
	writeTest(t, filepath.Join(home, ".p10k.zsh"), "typeset -g POWERLEVEL9K_MODE=nerdfont-v3\n")
	if plan, err := e.PlanRestore(r); err != nil || len(plan.Actions) != 1 {
		t.Fatal(plan.Actions, err)
	}
	// A real secret on a line heron keeps still stops it.
	writeTest(t, filepath.Join(home, ".p10k.zsh"), "export OPENAI_API_KEY=sk-abcdefghijklmnopqrstuvwxyz012345\n")
	if s, _ := e.FileSecrets(r); len(s) == 0 {
		t.Fatal("secret not found")
	}
}
