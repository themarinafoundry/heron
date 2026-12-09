package settings

import (
	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectMasksAndRespectsNever(t *testing.T) {
	home := t.TempDir()
	config := t.TempDir()
	p, err := policy.New(home)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"theme":"dark","apiKey":"very-private-value"}`), 0600); err != nil {
		t.Fatal(err)
	}
	r := recipes.Recipe{Cask: "app", JSON: []recipes.JSON{{Path: "~/settings.json", Include: []string{"*"}}}}
	e := Engine{Home: home, Config: config, Policy: p}
	items, err := e.Inspect(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items", len(items))
	}
	for _, item := range items {
		if item.Key == "apiKey" && (!item.Blocked || item.Display != "[masked]" || strings.Contains(item.Display, "very-private-value")) {
			t.Fatalf("secret was not masked: %+v", item)
		}
	}
	r.Never.Items = []string{"~/settings.json # forbidden"}
	items, err = e.Inspect(r)
	if err != nil || len(items) != 0 {
		t.Fatalf("never-read file inspected: %+v %v", items, err)
	}
}

func TestInspectFilesWarningsAndStableExclusions(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	p, _ := policy.New(home)
	os.MkdirAll(filepath.Join(home, "themes"), 0700)
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"editor":{"theme":"dark"},"apiKey":"secret"}`), 0600)
	os.WriteFile(filepath.Join(home, "themes", "a.json"), []byte(`{"color":"red"}`), 0600)
	os.WriteFile(filepath.Join(home, "bad.json"), []byte(`{`), 0600)
	os.Symlink(filepath.Join(home, "settings.json"), filepath.Join(home, "linked.json"))
	ex := map[string]bool{ExclusionID("~/linked.json", "editor.theme"): true}
	if err := WriteExclusions(filepath.Join(config, "settings", "app", "exclude.txt"), ex); err != nil {
		t.Fatal(err)
	}
	r := recipes.Recipe{Cask: "app", Files: []recipes.File{{Path: "~/bad.json"}, {Path: "~/linked.json"}, {Path: "~/themes/"}}}
	e := Engine{Home: home, Config: config, Policy: p}
	items, warnings, err := e.InspectWithWarnings(r)
	if err != nil || len(warnings) != 1 || len(items) != 3 {
		t.Fatalf("items=%+v warnings=%v err=%v", items, warnings, err)
	}
	got := map[string]Item{}
	for _, it := range items {
		got[ExclusionID(it.Source, it.Key)] = it
	}
	if !got[ExclusionID("~/linked.json", "editor.theme")].Excluded || !got[ExclusionID("~/linked.json", "apiKey")].Blocked || got[ExclusionID("~/themes/a.json", "color")].Display != `"red"` {
		t.Fatalf("%+v", got)
	}
}
func TestVersionOrder(t *testing.T) {
	if !versionLess("PyCharm2025.9", "PyCharm2025.10") || versionLess("PyCharm2025.10", "PyCharm2025.9") {
		t.Fatal("numeric version order")
	}
}
func TestGhosttyKeys(t *testing.T) {
	home := t.TempDir()
	p, _ := policy.New(home)
	os.WriteFile(filepath.Join(home, "config"), []byte("keybind = one\nkeybind = two\ntoken = abc\n"), 0600)
	e := Engine{Home: home, Config: t.TempDir(), Policy: p}
	items, err := e.Inspect(recipes.Recipe{Cask: "ghostty", Files: []recipes.File{{Path: "~/config"}}})
	if err != nil || len(items) != 3 || items[1].Key != "keybind[1]" || !items[2].Blocked {
		t.Fatalf("%+v %v", items, err)
	}
}

type sqliteRunner struct{ queries []string }

func (r *sqliteRunner) Run(_ string, args ...string) ([]byte, error) {
	q := args[len(args)-1]
	r.queries = append(r.queries, q)
	if strings.HasPrefix(q, "pragma") {
		return []byte(`[{"name":"theme"}]`), nil
	}
	return []byte(`[{"theme":"dark"}]`), nil
}
func (*sqliteRunner) Interactive(string, ...string) error { return nil }
func TestSQLiteMissingColumn(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "db"), nil, 0600)
	p, _ := policy.New(home)
	runner := &sqliteRunner{}
	e := Engine{Home: home, Config: t.TempDir(), Policy: p, Runner: runner}
	items, warnings, err := e.InspectWithWarnings(recipes.Recipe{Cask: "app", SQLite: []recipes.SQLite{{Path: "~/db", Table: "settings", Where: "id=1", Columns: []string{"theme", "missing"}}}})
	if err != nil || len(warnings) != 1 || len(items) != 1 || items[0].Key != "theme" || strings.Contains(runner.queries[1], "missing") {
		t.Fatalf("%+v %v %v %v", items, warnings, runner.queries, err)
	}
}
func TestSymlinkPolicyAndRecipeNever(t *testing.T) {
	home := t.TempDir()
	p, _ := policy.New(home)
	os.Mkdir(filepath.Join(home, ".ssh"), 0700)
	os.WriteFile(filepath.Join(home, ".ssh", "secret"), []byte(`{"theme":"x"}`), 0600)
	os.Symlink(filepath.Join(home, ".ssh", "secret"), filepath.Join(home, "link"))
	e := Engine{Home: home, Config: t.TempDir(), Policy: p}
	r := recipes.Recipe{Cask: "app", Files: []recipes.File{{Path: "~/link"}}}
	items, _, err := e.InspectWithWarnings(r)
	if err != nil || len(items) != 0 {
		t.Fatalf("%v %v", items, err)
	}
	os.WriteFile(filepath.Join(home, "target"), []byte(`{"theme":"x"}`), 0600)
	os.Remove(filepath.Join(home, "link"))
	os.Symlink(filepath.Join(home, "target"), filepath.Join(home, "link"))
	r.Never.Items = []string{"~/target"}
	items, _, err = e.InspectWithWarnings(r)
	if err != nil || len(items) != 0 {
		t.Fatalf("%v %v", items, err)
	}
}
