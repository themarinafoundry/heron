package recipes

import "testing"

func TestEncodeCustomRoundTrip(t *testing.T) {
	a := CustomApp{Name: `My "Tool"`, Locations: []string{"~/.config/my tool/config.json", "~/.config/mytool/themes/"}}
	s, err := EncodeCustom(a)
	if err != nil {
		t.Fatal(err)
	}
	want := "[[app]]\nname       = \"My \\\"Tool\\\"\"\nlocations  = [\n  \"~/.config/my tool/config.json\",\n  \"~/.config/mytool/themes/\",\n]\n"
	if s != want {
		t.Fatalf("got\n%s", s)
	}
	apps, err := ParseCustom([]byte(s), t.TempDir())
	if err != nil || len(apps) != 1 || apps[0].Name != a.Name || len(apps[0].Locations) != 2 {
		t.Fatalf("%+v %v", apps, err)
	}
}

func TestHomeRelative(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/me/.config/x.json": "~/.config/x.json",
		"/Users/me/.config/dir/":   "~/.config/dir/",
		"~/.config/x":              "~/.config/x",
		"/etc/hosts":               "/etc/hosts",
		"/Users/me":                "/Users/me",
		"/Users/meow/x":            "/Users/meow/x",
	} {
		if got := HomeRelative("/Users/me", in); got != want {
			t.Errorf("%s: got %s want %s", in, got, want)
		}
	}
}
