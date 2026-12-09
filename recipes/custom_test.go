package recipes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomParseAndMapping(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := t.TempDir()
	valid := `[[app]]
name="My Tool"
locations=["~/Library/Preferences/com.example.plist", "~/.config/tool/", "~/.config/tool.json", "~/.toolrc"]
`
	cases := []struct{ data, want string }{
		{valid, ""}, {valid + "extra=1\n", "extra"}, {"[[app]]\nlocations=['~/.x']\n", "required"}, {"[[app]]\nname='x'\n", "required"}, {valid + valid, "duplicate"},
		{"[[app]]\nname='x'\nlocations=['/tmp/x']\n", "home-relative"}, {"[[app]]\nname='x'\nlocations=['~/x/../y']\n", "home-relative"}, {"[[app]]\nname='x'\nlocations=['~/x/*']\n", "home-relative"}, {"[[app]]\nname='x'\nlocations=['~/.ssh/id_rsa']\n", "blocked by policy"},
	}
	for _, c := range cases {
		_, err := ParseCustom([]byte(c.data), home)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%q: %v, want %s", c.data, err, c.want)
		}
	}
	if err := os.WriteFile(filepath.Join(config, "app-settings.toml"), []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	all, err := Load(config)
	if err != nil {
		t.Fatal(err)
	}
	r := all[len(all)-1]
	if r.Cask != "my-tool" || r.Status != "custom" || len(r.Defaults) != 1 || r.Defaults[0].Domain != "com.example" || len(r.JSON) != 1 || len(r.Files) != 2 {
		t.Fatalf("mapping: %+v", r)
	}
}
func TestCustomMerge(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	data := `[[app]]
name="Zed extra"
cask="zed"
locations=["~/.config/zed/settings.json", "~/.config/zed/extra.json", "~/.config/zed/extra.json"]
`
	if err := os.WriteFile(filepath.Join(dir, "app-settings.toml"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	all, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		if r.Cask == "zed" {
			if r.Status == "custom" || len(r.CustomLocations) != 1 || len(r.JSON) != 1 {
				t.Fatalf("merge: %+v", r)
			}
			return
		}
	}
	t.Fatal("missing zed")
}
