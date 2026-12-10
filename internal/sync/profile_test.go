package sync

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const profileApps = "cask zed +settings\nbrew antidote\ncask orca\n"

func TestProfilePathsAndListing(t *testing.T) {
	for _, name := range []string{"", "default", "vm"} {
		wantName := name
		if wantName == "" {
			wantName = "default"
		}
		file := profilePath(name)
		if file != "profiles/"+wantName+".json" || !isProfileFile(file) || profileName(file) != wantName {
			t.Fatalf("profile %q has invalid path %q", name, file)
		}
	}
	e, _ := fileEngine(t, "")
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	profiles, err := e.Profiles()
	want := []ProfileInfo{
		{Name: "default", File: "profiles/default.json", Apps: 3, Active: true},
		{Name: "vm", File: "profiles/vm.json", Apps: 1},
	}
	if err != nil || !reflect.DeepEqual(profiles, want) {
		t.Fatalf("profiles = %+v, %v; want %+v", profiles, err, want)
	}
}

func profileFixture(t *testing.T, e *Engine) []ProfileApp {
	t.Helper()
	writeTree(t, e.Paths.Config, map[string]string{
		"heron.txt": profileApps,
		"settings/zed/home/.config/zed/settings.json": "{\"theme\":\"dark\"}\n",
		"settings/zsh/home/.zshrc":                    "setopt auto_cd\n",
	})
	choices, err := e.ProfileChoices("default")
	if err != nil {
		t.Fatal(err)
	}
	return choices
}

func profilePicked(choices []ProfileApp) []ProfileApp {
	var picked []ProfileApp
	for _, choice := range choices {
		if choice.ID == "zed" || choice.ID == "zsh" {
			picked = append(picked, choice)
		}
	}
	return picked
}

func profileReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func profileReadBundle(t *testing.T, e *Engine, name string) Bundle {
	t.Helper()
	b, err := decodeBundle(profileReadFile(t, filepath.Join(e.Paths.Config, profilePath(name))))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProfileChoicesAndCreateProfile(t *testing.T) {
	e, _ := fileEngine(t, "")
	choices := profileFixture(t, e)
	want := []ProfileApp{
		{Line: "cask zed +settings", ID: "zed"},
		{Line: "brew antidote"},
		{Line: "cask orca"},
		{ID: "zsh"},
	}
	if !reflect.DeepEqual(choices, want) {
		t.Fatalf("choices = %+v, want %+v", choices, want)
	}
	if err := e.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	b := profileReadBundle(t, e, "vm")
	if !reflect.DeepEqual(b.Apps, []string{"cask zed +settings"}) {
		t.Fatalf("vm apps = %q", b.Apps)
	}
	if len(b.Settings) != 2 || len(b.Settings["zed"]) != 1 || len(b.Settings["zsh"]) != 1 {
		t.Fatalf("vm settings = %+v", b.Settings)
	}
	if b.Settings["zed"][0].Content != "{\"theme\":\"dark\"}\n" || b.Settings["zsh"][0].Content != "setopt auto_cd\n" {
		t.Fatalf("settings contents changed: %+v", b.Settings)
	}
	for _, name := range []string{"vm", "default", "Bad Name"} {
		t.Run(name, func(t *testing.T) {
			if err := e.CreateProfile(name, "default", profilePicked(choices)); err == nil {
				t.Fatalf("CreateProfile(%q) succeeded", name)
			}
		})
	}
}

func TestUseProfileSavesAndRestores(t *testing.T) {
	e, _ := fileEngine(t, "")
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	original := profileReadFile(t, filepath.Join(e.Paths.Config, defaultProfileFile))
	if err := e.UseProfile("vm"); err != nil {
		t.Fatal(err)
	}
	if e.Profile() != "vm" {
		t.Fatalf("active profile = %q", e.Profile())
	}
	if got := string(profileReadFile(t, filepath.Join(e.Paths.State, "profile"))); got != "vm\n" {
		t.Fatalf("persisted profile = %q", got)
	}
	if got := string(profileReadFile(t, filepath.Join(e.Paths.Config, "heron.txt"))); got != "cask zed +settings\n" {
		t.Fatalf("vm folder apps = %q", got)
	}
	if got := string(profileReadFile(t, filepath.Join(e.Paths.Config, "settings/zed/home/.config/zed/settings.json"))); got != "{\"theme\":\"dark\"}\n" {
		t.Fatalf("vm settings = %q", got)
	}
	backups, err := filepath.Glob(filepath.Join(e.Paths.State, "backups", "profile", "*", "heron.txt"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("profile backups = %v: %v", backups, err)
	}
	if got := string(profileReadFile(t, backups[0])); got != profileApps {
		t.Fatalf("backed up apps = %q", got)
	}
	write(t, e, "heron.txt", "cask zed +settings\nbrew jq\n")
	if err := e.pack(); err != nil {
		t.Fatal(err)
	}
	if got := profileReadBundle(t, e, "vm").Apps; !reflect.DeepEqual(got, []string{"cask zed +settings", "brew jq"}) {
		t.Fatalf("packed vm apps = %q", got)
	}
	if got := profileReadFile(t, filepath.Join(e.Paths.Config, defaultProfileFile)); !bytes.Equal(got, original) {
		t.Fatal("packing vm changed profiles/default.json")
	}
	if err := e.UseProfile("default"); err != nil {
		t.Fatal(err)
	}
	if e.Profile() != "default" || string(profileReadFile(t, filepath.Join(e.Paths.Config, "heron.txt"))) != profileApps {
		t.Fatal("switching to default did not restore the full app list")
	}
	before, err := e.folder()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.UseProfile("nope"); err == nil {
		t.Fatal("missing profile accepted")
	}
	after, err := e.folder()
	if err != nil || e.Profile() != "default" || !reflect.DeepEqual(before, after) {
		t.Fatalf("failed switch changed active profile or folder: %v", err)
	}
}

func TestDeleteProfile(t *testing.T) {
	e, _ := fileEngine(t, "")
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteProfile("default"); err == nil {
		t.Fatal("deleted default profile")
	}
	if err := e.UseProfile("vm"); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteProfile("vm"); err == nil {
		t.Fatal("deleted active profile")
	}
	if _, err := os.Stat(filepath.Join(e.Paths.Config, "profiles/vm.json")); err != nil {
		t.Fatal("rejected deletion removed vm:", err)
	}
	if err := e.UseProfile("default"); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteProfile("vm"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.Paths.Config, "profiles/vm.json")); !os.IsNotExist(err) {
		t.Fatalf("deleted profile still exists: %v", err)
	}
}

func TestExportImportInactiveProfile(t *testing.T) {
	e, _ := fileEngine(t, "")
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	before, err := e.folder()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "vm-export.json")
	if err := e.ExportProfile("vm", file); err != nil {
		t.Fatal(err)
	}
	b, err := decodeBundle(profileReadFile(t, file))
	if err != nil {
		t.Fatal(err)
	}
	if b.Exported == "" || !reflect.DeepEqual(b.Apps, []string{"cask zed +settings"}) {
		t.Fatalf("exported bundle = %+v", b)
	}
	if err := e.ImportProfile(file, "vm2", true); err != nil {
		t.Fatal(err)
	}
	imported := profileReadBundle(t, e, "vm2")
	b.Exported = ""
	if !reflect.DeepEqual(imported, b) {
		t.Fatalf("imported bundle = %+v, want %+v", imported, b)
	}
	after, err := e.folder()
	if err != nil || !reflect.DeepEqual(before, after) || e.Profile() != "default" {
		t.Fatalf("export/import changed folder or active profile: %v", err)
	}
}

func TestProfilesSyncAcrossMacs(t *testing.T) {
	bare, a, _ := setup(t)
	b, _ := clone(t, bare)
	choices := profileFixture(t, a)
	if err := a.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	if got := tracked(t, a); got != ".gitignore\nprofiles/default.json\nprofiles/vm.json" {
		t.Fatalf("tracked files:\n%s", got)
	}
	if got := gitTest(t, "--git-dir", bare, "rev-parse", "main"); got != a.head() {
		t.Fatal("creating vm did not push")
	}
	if err := b.Review(true); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(profileReadBundle(t, b, "vm"), profileReadBundle(t, a, "vm")) {
		t.Fatal("review did not fetch vm")
	}
	if err := b.UseProfile("vm"); err != nil {
		t.Fatal(err)
	}
	if got := string(profileReadFile(t, filepath.Join(b.Paths.Config, "heron.txt"))); got != "cask zed +settings\n" {
		t.Fatalf("Mac B vm apps = %q", got)
	}
	write(t, a, "heron.txt", profileApps+"brew jq\n")
	if err := a.AutoSync("default apps"); err != nil {
		t.Fatal(err)
	}
	write(t, b, "heron.txt", "cask zed +settings\nbrew ripgrep\n")
	if err := b.AutoSync("vm apps"); err != nil {
		t.Fatal(err)
	}
	if err := b.Review(true); err != nil {
		t.Fatal("different profiles must merge:", err)
	}
	if got := gitTest(t, "--git-dir", bare, "rev-parse", "main"); got != b.head() {
		t.Fatal("merged profiles were not pushed")
	}
	in, err := a.Incoming()
	if err != nil {
		t.Fatal(err)
	}
	if in.Count == 0 || !strings.Contains(strings.Join(in.Groups.Low, "\n"), "profile vm:") {
		t.Fatalf("vm change missing from LOW incoming group: %+v", in)
	}
	if strings.Contains(strings.Join(append(append([]string{}, in.Groups.High...), in.Groups.Medium...), "\n"), "profile vm:") {
		t.Fatalf("inactive vm change reported above LOW: %+v", in.Groups)
	}
	if err := a.Review(true); err != nil {
		t.Fatal(err)
	}
	for _, e := range []*Engine{a, b} {
		if got := profileReadBundle(t, e, "default").Apps; !reflect.DeepEqual(got, lines([]byte(profileApps+"brew jq\n"))) {
			t.Fatalf("merged default apps = %q", got)
		}
		if got := profileReadBundle(t, e, "vm").Apps; !reflect.DeepEqual(got, []string{"cask zed +settings", "brew ripgrep"}) {
			t.Fatalf("merged vm apps = %q", got)
		}
	}
	if a.Profile() != "default" || b.Profile() != "vm" {
		t.Fatal("sync changed a Mac's active profile")
	}
}

func TestIncomingInactiveDefaultAcrossMove(t *testing.T) {
	bare, a, _ := setup(t)
	choices := profileFixture(t, a)
	if err := a.CreateProfile("vm", "default", profilePicked(choices)); err != nil {
		t.Fatal(err)
	}
	legacyProfileRepo(t, a)
	gitTest(t, "-C", a.Paths.Config, "push", "-q")
	b, _ := clone(t, bare)
	if err := b.setProfile("vm"); err != nil {
		t.Fatal(err)
	}
	if err := b.unpack("profile"); err != nil {
		t.Fatal(err)
	}
	if err := a.AutoSync("migrate"); err != nil {
		t.Fatal(err)
	}
	in, err := b.Incoming()
	if err != nil || in.Count != 1 || in.AppsChanged || in.SettingsChanged || len(in.Groups.Low) != 0 {
		t.Fatalf("path-only migration changed inactive default: %+v, %v", in, err)
	}
	write(t, a, "heron.txt", profileApps+"brew jq\n")
	if err := a.AutoSync("default apps"); err != nil {
		t.Fatal(err)
	}
	in, err = b.Incoming()
	want := []string{"profile default: changed (not the profile this Mac uses)"}
	if err != nil || in.AppsChanged || in.SettingsChanged || !reflect.DeepEqual(in.Groups.Low, want) {
		t.Fatalf("inactive default review = %+v, %v", in, err)
	}
}
