package sync

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEditProfileApps(t *testing.T) {
	e, _ := fileEngine(t, "")
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", choices); err != nil {
		t.Fatal(err)
	}
	b := profileReadBundle(t, e, "vm")
	b.Apps = []string{"# keep this", "cask zed +settings", "brew jq", "", "cask orca"}
	if err := e.writeProfile("vm", b); err != nil {
		t.Fatal(err)
	}
	before := profileReadBundle(t, e, "default")
	if err := e.EditProfileApps("vm", []string{"brew jq +service", "brew ripgrep", "brew ripgrep"}, []string{"cask orca"}); err != nil {
		t.Fatal(err)
	}
	got := profileReadBundle(t, e, "vm")
	want := []string{"# keep this", "cask zed +settings", "brew jq", "", "brew ripgrep"}
	if !reflect.DeepEqual(got.Apps, want) {
		t.Fatalf("apps %q want %q", got.Apps, want)
	}
	b.Apps = want
	if !reflect.DeepEqual(got, b) {
		t.Fatal("editing apps changed other profile fields")
	}
	if !reflect.DeepEqual(profileReadBundle(t, e, "default"), before) || e.Profile() != "default" {
		t.Fatal("editing inactive changed active profile")
	}
	for _, tt := range []struct {
		name        string
		add, remove []string
	}{
		{"../bad", nil, nil}, {"default", nil, nil}, {"missing", nil, nil},
		{"vm", []string{"not-valid"}, nil}, {"vm", nil, []string{"cask"}},
	} {
		if err := e.EditProfileApps(tt.name, tt.add, tt.remove); err == nil {
			t.Fatalf("accepted %+v", tt)
		}
	}
	if !reflect.DeepEqual(profileReadBundle(t, e, "vm"), got) {
		t.Fatal("failed edit mutated profile")
	}
}
func TestEditProfileAppsThenAutoSync(t *testing.T) {
	bare, e, _ := setup(t)
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", choices); err != nil {
		t.Fatal(err)
	}
	before := e.head()
	if err := e.EditProfileApps("vm", []string{"brew jq"}, []string{"cask orca"}); err != nil {
		t.Fatal(err)
	}
	if e.head() != before {
		t.Fatal("an edit must not commit by itself")
	}
	if err := e.AutoSync("profile apps"); err != nil {
		t.Fatal(err)
	}
	if e.head() == before || gitTest(t, "--git-dir", bare, "rev-parse", "main") != e.head() {
		t.Fatal("AutoSync did not commit and push the edit")
	}
}

func TestSettingsOnlyCopyAndDrop(t *testing.T) {
	_, e, _ := setup(t)
	profileFixture(t, e)
	// vm starts with zed's app line but no settings at all.
	if err := e.CreateProfile("vm", "default", nil); err != nil {
		t.Fatal(err)
	}
	ids, err := e.SettingsOnly("default")
	if err != nil || strings.Join(ids, ",") != "zsh" {
		t.Fatalf("default: %v %v", ids, err) // zed has an app line, zsh does not
	}
	if ids, _ = e.SettingsOnly("vm"); len(ids) != 0 {
		t.Fatal("vm", ids)
	}
	if err = e.CopySettings("vm", "zsh"); err != nil {
		t.Fatal(err)
	}
	b := profileReadBundle(t, e, "vm")
	if len(b.Settings["zsh"]) != 1 || b.Settings["zsh"][0].Content != "setopt auto_cd\n" {
		t.Fatalf("copied %+v", b.Settings["zsh"])
	}
	if ids, _ = e.SettingsOnly("vm"); strings.Join(ids, ",") != "zsh" {
		t.Fatal("vm after copy", ids)
	}
	if err = e.CopySettings("vm", "nothing-here"); !errors.Is(err, ErrNoSavedSettings) {
		t.Fatal("copied settings no profile has", err)
	}
	// An app's settings come along too (the main screen copies them when adding the app),
	// and settings a profile already has are kept.
	if err = e.CopySettings("vm", "zed"); err != nil || len(profileReadBundle(t, e, "vm").Settings["zed"]) == 0 {
		t.Fatal("zed settings not copied", err)
	}
	vm := profileReadBundle(t, e, "vm")
	vm.Settings["zsh"][0].Content = "setopt vm_only\n"
	if err = e.writeProfile("vm", vm); err != nil {
		t.Fatal(err)
	}
	if err = e.CopySettings("vm", "zsh"); err != nil || profileReadBundle(t, e, "vm").Settings["zsh"][0].Content != "setopt vm_only\n" {
		t.Fatal("overwrote the profile's own settings", err)
	}
	if err = e.CopySettings("default", "zsh"); err == nil {
		t.Fatal("copied into the active profile")
	}
	if err = e.DropSettings("vm", "zsh"); err != nil {
		t.Fatal(err)
	}
	if _, ok := profileReadBundle(t, e, "vm").Settings["zsh"]; ok {
		t.Fatal("drop")
	}
	if err = e.DropSettings("default", "zsh"); err == nil {
		t.Fatal("dropped from the active profile")
	}
}

// The main screen saves on quit with SaveLocal: one commit on this Mac, nothing pushed.
func TestSaveLocalCommitsWithoutPushing(t *testing.T) {
	bare, e, _ := setup(t)
	choices := profileFixture(t, e)
	if err := e.CreateProfile("vm", "default", choices); err != nil {
		t.Fatal(err)
	}
	pushed := gitTest(t, "--git-dir", bare, "rev-parse", "main")
	before := e.head()
	if err := e.EditProfileApps("vm", []string{"brew jq"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.SaveLocal("profile apps"); err != nil {
		t.Fatal(err)
	}
	if e.head() == before {
		t.Fatal("SaveLocal did not commit")
	}
	if gitTest(t, "--git-dir", bare, "rev-parse", "main") != pushed {
		t.Fatal("SaveLocal pushed")
	}
}
