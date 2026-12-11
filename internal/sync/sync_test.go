package sync

import (
	"bytes"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitTest(t *testing.T, args ...string) string {
	t.Helper()
	b, e := exec.Command("git", args...).CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %v: %s", args, e, b)
	}
	return strings.TrimSpace(string(b))
}
func setup(t *testing.T) (string, *Engine, *bytes.Buffer) {
	t.Helper()
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Test")
	t.Setenv("GIT_CONFIG_KEY_1", "user.email")
	t.Setenv("GIT_CONFIG_VALUE_1", "test@example.invalid")
	d := t.TempDir()
	bare := filepath.Join(d, "remote.git")
	gitTest(t, "init", "--bare", "--initial-branch=main", bare)
	p := config.Paths{Config: filepath.Join(d, "a"), State: filepath.Join(d, "state-a")}
	out := new(bytes.Buffer)
	e, err := New(p, brew.ExecRunner{}, out, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Init("", bare, ""); err != nil {
		t.Fatal(err)
	}
	return bare, e, out
}
func write(t *testing.T, e *Engine, path, body string) {
	t.Helper()
	p := filepath.Join(e.Paths.Config, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func clone(t *testing.T, bare string) (*Engine, *bytes.Buffer) {
	t.Helper()
	d := t.TempDir()
	o := new(bytes.Buffer)
	e, err := New(config.Paths{Config: filepath.Join(d, "b"), State: filepath.Join(d, "state")}, brew.ExecRunner{}, o, strings.NewReader("n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Init(bare, "", ""); err != nil {
		t.Fatal(err)
	}
	return e, o
}

type ghRunner struct {
	brew.ExecRunner
	calls [][]string
	fail  bool
}

func (r *ghRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "gh" {
		r.calls = append(r.calls, append([]string{name}, args...))
		if r.fail {
			return nil, fmt.Errorf("auth failed")
		}
		return []byte("https://github.com/test/private\n"), nil
	}
	return r.ExecRunner.Run(name, args...)
}
func TestCreatePrivate(t *testing.T) {
	_, a, _ := setup(t)
	r := &ghRunner{fail: true}
	a.Runner = r
	if err := a.Init("", "", "name"); err == nil || len(r.calls) != 1 {
		t.Fatal("authentication should fail")
	}
	r.fail = false
	r.calls = nil
	if err := a.Init("", "", "name"); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(r.calls[1], " ")
	if !strings.Contains(got, "gh repo create name --private --source ") || !strings.HasSuffix(got, " --remote origin --push") {
		t.Fatal(got)
	}
}

const legacyGitignore = `# heron syncs only heron.json. Everything else in this folder is this Mac's
# expanded copy of it, rebuilt from heron.json after every sync.
/*
!/heron.json
!/profiles/
!/.gitignore
`

func TestGitHint(t *testing.T) {
	for msg, want := range map[string]string{
		"git@github.com: Permission denied (publickey).":                         "HTTPS address",
		"Host key verification failed.":                                          "ssh -T git@github.com",
		"remote: Repository not found.":                                          "gh auth setup-git",
		"fatal: could not read Username for 'https://github.com'":                "gh auth login",
		"fatal: unable to access 'https://github.com/x': Could not resolve host": "internet connection",
		"something else": "",
	} {
		got := gitHint(fmt.Errorf("%s", msg))
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: hint %q, want it to mention %q", msg, got, want)
		}
	}
}
