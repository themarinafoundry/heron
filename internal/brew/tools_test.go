package brew

import (
	"errors"
	"os"
	"strings"
	"testing"
)

type toolRunner struct {
	fail  map[string]bool
	out   map[string]string
	calls []string
}

func (r *toolRunner) Run(n string, a ...string) ([]byte, error) {
	c := strings.TrimSpace(n + " " + strings.Join(a, " "))
	r.calls = append(r.calls, c)
	if r.fail[c] {
		return nil, errors.New("failed")
	}
	return []byte(r.out[c]), nil
}
func (r *toolRunner) Interactive(n string, a ...string) error {
	r.calls = append(r.calls, "! "+strings.TrimSpace(n+" "+strings.Join(a, " ")))
	return nil
}

func answer(t *testing.T, s string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; r.Close() })
	_, _ = w.WriteString(s)
	w.Close()
}

func fakePath(t *testing.T, found map[string]bool) {
	t.Helper()
	old := lookPath
	lookPath = func(c string) (string, error) {
		if found[c] {
			return "/bin/" + c, nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = old })
}

func TestToolPresent(t *testing.T) {
	fakePath(t, map[string]bool{"git": true})
	r := &toolRunner{}
	if err := Tool(r, "git", "git", ""); err != nil || len(r.calls) != 1 || r.calls[0] != "/bin/git --version" {
		t.Fatal(err, r.calls)
	}
}

func TestToolDeclined(t *testing.T) {
	fakePath(t, map[string]bool{})
	answer(t, "n\n")
	r := &toolRunner{}
	if err := Tool(r, "gh", "gh", ""); err == nil || !strings.Contains(err.Error(), "brew install gh") {
		t.Fatal(err)
	}
	for _, c := range r.calls {
		if strings.HasPrefix(c, "!") {
			t.Fatal("installed without consent:", r.calls)
		}
	}
}

func TestToolStubInstalls(t *testing.T) {
	if _, err := Find(); err != nil {
		t.Skip("needs Homebrew")
	}
	fakePath(t, map[string]bool{"git": true})
	answer(t, "y\n")
	r := &toolRunner{fail: map[string]bool{"/bin/git --version": true}}
	if err := Tool(r, "git", "git", ""); err != nil {
		t.Fatal(err)
	}
	if last := r.calls[len(r.calls)-1]; !strings.HasSuffix(last, "brew install git") {
		t.Fatal(r.calls)
	}
}

func TestGitHubSignIn(t *testing.T) {
	answer(t, "y\ny\n")
	r := &toolRunner{fail: map[string]bool{"gh auth status": true}}
	if err := GitHubSignIn(r, true); err != nil {
		t.Fatal(err)
	}
	want := "gh auth status, ! gh auth login, git config --global --get-all credential.https://github.com.helper, ! gh auth setup-git"
	if got := strings.Join(r.calls, ", "); got != want {
		t.Fatal(got)
	}

	r = &toolRunner{out: map[string]string{"git config --global --get-all credential.https://github.com.helper": "\n!/opt/homebrew/bin/gh auth git-credential\n"}}
	if err := GitHubSignIn(r, true); err != nil || len(r.calls) != 2 {
		t.Fatal(err, r.calls)
	}
	r = &toolRunner{}
	if err := GitHubSignIn(r, false); err != nil || len(r.calls) != 1 {
		t.Fatal(err, r.calls)
	}
}

func TestGitHubHTTPS(t *testing.T) {
	for url, want := range map[string]bool{
		"https://github.com/me/my-macs.git": true,
		"HTTPS://GitHub.com/me/x":           true,
		"git@github.com:me/my-macs.git":     false,
		"https://gitlab.com/me/x":           false,
		"":                                  false,
	} {
		if GitHubHTTPS(url) != want {
			t.Error(url)
		}
	}
}
