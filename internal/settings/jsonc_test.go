package settings

import (
	"path/filepath"
	"testing"
)

func TestParseJSONC(t *testing.T) {
	for _, tc := range []struct {
		in    string
		valid bool
	}{{`{"url":"https://example.com/a//b", // comment
 "x":[1,2,], /* comment */}`, true}, {`{"x":1} /*`, false}, {`{"x": 1} {}`, false}} {
		_, err := ParseJSONC([]byte(tc.in))
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.in, err)
		}
	}
}
func TestMatches(t *testing.T) {
	for _, tc := range []struct {
		k    string
		want bool
	}{{"settings.editor.font", true}, {"settings.theme", true}, {"settings.editorMigrated", false}, {"other", false}} {
		if got := Matches(tc.k, []string{"settings.editor*", "settings.theme"}, []string{"settings.*Migrated*"}); got != tc.want {
			t.Errorf("%s: %v", tc.k, got)
		}
	}
}
func TestExclusions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exclude.txt")
	want := map[string]bool{"json:theme": true, "defaults:theme": true}
	if err := WriteExclusions(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadExclusions(p)
	if err != nil || len(got) != 2 || !got["json:theme"] || !got["defaults:theme"] {
		t.Fatalf("%v %v", got, err)
	}
}
