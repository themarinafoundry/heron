package recipes

import "testing"

func TestMatch(t *testing.T) {
	for _, s := range []string{"stablyai/orca/orca", "orca", "ghostty"} {
		ok, e := Match(s)
		if e != nil || !ok {
			t.Errorf("%s: %v %v", s, ok, e)
		}
	}
	ok, e := Match("unknown-cask")
	if e != nil || ok {
		t.Fatal(ok, e)
	}
}
