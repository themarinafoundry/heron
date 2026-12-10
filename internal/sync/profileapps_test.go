package sync

import (
	"reflect"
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
