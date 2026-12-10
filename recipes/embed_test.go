package recipes

import "testing"

func TestMatch(t *testing.T) {
	for _, s := range []string{"stablyai/orca/orca", "orca", "ghostty"} {
		ok, e := Match("cask", s)
		if e != nil || !ok {
			t.Errorf("%s: %v %v", s, ok, e)
		}
	}
	ok, e := Match("cask", "unknown-cask")
	if e != nil || ok {
		t.Fatal(ok, e)
	}
}

func TestFormulaAndSystemRecipes(t *testing.T) {
	r, err := Parse([]byte("schema = 1\nname = \"Antidote\"\nformula = \"antidote\"\nstatus = \"verified\"\n"))
	if err != nil || r.Cask != "antidote" || r.Kind() != "brew" {
		t.Fatalf("formula: %+v %v", r, err)
	}
	if !r.Covers("brew", "antidote") || r.Covers("cask", "antidote") {
		t.Fatal("formula recipe should cover only the brew entry")
	}
	r, err = Parse([]byte("schema = 1\nname = \"Zsh\"\nsystem = true\nstatus = \"verified\"\n"))
	if err != nil || r.Cask != "zsh" || r.Kind() != "" || r.Covers("brew", "zsh") {
		t.Fatalf("system: %+v %v", r, err)
	}
	for _, bad := range []string{
		"schema = 1\nname = \"X\"\nstatus = \"verified\"\n",
		"schema = 1\nname = \"X\"\ncask = \"x\"\nformula = \"x\"\nstatus = \"verified\"\n",
		"schema = 1\nname = \"X\"\nformula = \"x\"\nsystem = true\nstatus = \"verified\"\n",
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, kind := range []string{"brew", "cask"} {
		if ok, err := Match(kind, "antidote"); err != nil || ok != (kind == "brew") {
			t.Errorf("Match(%s, antidote) = %v %v", kind, ok, err)
		}
	}
	if ok, _ := Match("brew", "zsh"); ok {
		t.Error("system recipe matched a brew entry")
	}
}
