package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		line string
		bad  bool
	}{{"brew git +service @work", false}, {"mas 123 Some App +settings", false}, {"cask foo +service", true}, {"mas abc App", true}, {"bad foo", true}, {"brew", true}} {
		t.Run(tt.line, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.line), "heron.txt")
			if (err != nil) != tt.bad {
				t.Fatal(err)
			}
		})
	}
}
func TestEffective(t *testing.T) {
	es := []Entry{{Name: "all"}, {Name: "work", Tags: []string{"work", "home"}}, {Name: "other", Tags: []string{"other"}}}
	got := Effective(es, map[string]bool{"home": true})
	if len(got) != 2 || got[1].Name != "work" {
		t.Fatal(got)
	}
}
func TestEdit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "heron.txt")
	os.WriteFile(p, []byte("# keep\nbrew git # comment\n\n"), 0644)
	if err := Add(p, Entry{Kind: "cask", Name: "foo"}); err != nil {
		t.Fatal(err)
	}
	if err := Remove(p, "git"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "# keep\n\ncask foo\n" {
		t.Fatal(string(b))
	}
}
func TestRemoveAmbiguous(t *testing.T) {
	p := filepath.Join(t.TempDir(), "heron.txt")
	if err := os.WriteFile(p, []byte("brew foo\ncask foo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(p, "foo"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
	if err := Remove(p, "foo", "cask"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "brew foo\n" {
		t.Fatal(string(b))
	}
}
