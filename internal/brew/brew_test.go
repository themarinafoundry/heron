package brew

import (
	"errors"
	"github.com/themarinafoundry/heron/internal/manifest"
	"os/exec"
	"strings"
	"testing"
)

func TestBrewfile(t *testing.T) {
	entries := []manifest.Entry{{Kind: "tap", Name: "a/b"}, {Kind: "brew", Name: "git", Service: true}, {Kind: "cask", Name: "foo"}, {Kind: "mas", Name: "123", AppName: "Some App"}, {Kind: "vscode", Name: "x"}, {Kind: "go", Name: "g"}, {Kind: "cargo", Name: "c"}, {Kind: "npm", Name: "n"}, {Kind: "uv", Name: "u"}}
	want := "tap \"a/b\", trusted: true\nbrew \"git\", restart_service: :changed\ncask \"foo\"\nmas \"Some App\", id: 123\nvscode \"x\"\ngo \"g\"\ncargo \"c\"\nnpm \"n\"\nuv \"u\"\n"
	if got := Brewfile(entries, Trust{Taps: map[string]bool{"a/b": true}}); got != want {
		t.Fatalf("%q", got)
	}
}

// Mirrors this author's Mac: mongodb/brew trusted as a tap, the Orca cask trusted
// on its own while its tap is not, oven-sh/bun neither.
var sample = []byte(`{"taps":["mongodb/brew","openai/tools"],"formulae":["openai/tools/tart","oven-sh/bun/bun"],"casks":["stablyai/orca/orca"],"commands":[]}`)

func TestTrust(t *testing.T) {
	tr, err := ParseTrust(sample)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		e    manifest.Entry
		want bool
	}{
		{manifest.Entry{Kind: "tap", Name: "mongodb/brew"}, true},
		{manifest.Entry{Kind: "tap", Name: "homebrew/cask"}, true},
		{manifest.Entry{Kind: "tap", Name: "stablyai/orca"}, false},
		{manifest.Entry{Kind: "brew", Name: "mongodb/brew/mongodb-community"}, true},
		{manifest.Entry{Kind: "cask", Name: "stablyai/orca/orca"}, true},
		{manifest.Entry{Kind: "cask", Name: "stablyai/orca/other"}, false},
		{manifest.Entry{Kind: "brew", Name: "redis"}, true},
		{manifest.Entry{Kind: "cask", Name: "t3-code"}, true},
	} {
		if got := tr.Trusted(c.e); got != c.want {
			t.Errorf("%s %s: got %v", c.e.Kind, c.e.Name, got)
		}
	}
	if !(Trust{Legacy: true}).Trusted(manifest.Entry{Kind: "tap", Name: "x/y"}) {
		t.Error("legacy Homebrew must trust everything")
	}
}

func TestBrewfileTrustedFlags(t *testing.T) {
	tr, _ := ParseTrust(sample)
	es := []manifest.Entry{{Kind: "tap", Name: "mongodb/brew"}, {Kind: "tap", Name: "stablyai/orca"}, {Kind: "cask", Name: "stablyai/orca/orca"}, {Kind: "brew", Name: "mongodb/brew/mongodb-community"}, {Kind: "tap", Name: "homebrew/cask"}}
	want := "tap \"mongodb/brew\", trusted: true\ntap \"stablyai/orca\"\ncask \"stablyai/orca/orca\", trusted: true\nbrew \"mongodb/brew/mongodb-community\"\ntap \"homebrew/cask\"\n"
	if got := Brewfile(es, tr); got != want {
		t.Fatalf("%q", got)
	}
}

func TestRunReportsStderr(t *testing.T) {
	_, err := ExecRunner{}.Run("git", "-C", t.TempDir(), "rev-parse", "--verify", "no-such-ref")
	if err == nil {
		t.Fatal("expected failure")
	}
	msg := err.Error()
	if !strings.Contains(msg, "fatal:") || !strings.Contains(msg, "exit status 128") {
		t.Fatalf("stderr missing from %q", msg)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 128 {
		t.Fatal("exit error not unwrapped")
	}
}
