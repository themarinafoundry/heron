package policy

import "testing"

func TestCheck(t *testing.T) {
	p, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		key     string
		value   any
		blocked bool
	}{
		{"theme", "dark", false}, {"apiKey", "abc", true}, {"oauthEnabled", true, false},
		{"settings", map[string]any{"password": "abc"}, true}, {"theme", []any{"someone@example.com"}, true},
		{"tokenLimit", 4096, false}, {"phoneNumber", 12345, true}, {"userId", 42, true}, {"userId", false, false},
		{"microphone", "default", false}, {"remote", "git@github.com:org/repo", false},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			got, _ := p.Check(c.key, c.value)
			if got != c.blocked {
				t.Errorf("got %v, want %v", got, c.blocked)
			}
		})
	}
}
func TestNeverRead(t *testing.T) {
	home := t.TempDir()
	p, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	if !p.NeverRead(home+"/.ssh/id_rsa") || p.NeverRead(home+"/.ssh-other") {
		t.Fatal("path boundary")
	}
}
