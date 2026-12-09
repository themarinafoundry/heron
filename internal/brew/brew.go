package brew

import (
	"context"
	"fmt"
	"github.com/themarinafoundry/heron/internal/manifest"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type Runner interface {
	Run(name string, args ...string) ([]byte, error)
	Interactive(name string, args ...string) error
}
type ExecRunner struct{}

func env() []string {
	return append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
}
func (ExecRunner) Run(name string, args ...string) ([]byte, error) {
	c := exec.Command(name, args...)
	c.Env = env()
	return c.Output()
}
func (ExecRunner) RunContext(ctx context.Context, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Env = env()
	return c.Output()
}
func (ExecRunner) Interactive(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Env = env()
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}
func Find() (string, error) {
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"} {
		if st, e := os.Stat(p); e == nil && !st.IsDir() && st.Mode()&0111 != 0 {
			return p, nil
		}
	}
	return exec.LookPath("brew")
}

// Brewfile renders entries for `brew bundle`. `trusted: true` is written only for
// non-official taps and items this Mac already trusts, because Homebrew Bundle
// adds every `trusted: true` entry to the installing Mac's trust store.
func Brewfile(entries []manifest.Entry, trust Trust) string {
	var b strings.Builder
	for _, e := range entries {
		if e.Kind == "mas" {
			fmt.Fprintf(&b, "mas %s, id: %s\n", strconv.Quote(e.AppName), e.Name)
			continue
		}
		fmt.Fprintf(&b, "%s %s", e.Kind, strconv.Quote(e.Name))
		switch {
		case trust.Legacy:
		case e.Kind == "tap" && !official(e.Name) && trust.Taps[strings.ToLower(e.Name)]:
			b.WriteString(", trusted: true")
		case (e.Kind == "brew" || e.Kind == "cask") && TapOf(e.Name) != "" && trust.ItemTrusted(e):
			b.WriteString(", trusted: true")
		}
		if e.Kind == "brew" && e.Service {
			b.WriteString(", restart_service: :changed")
		}
		b.WriteByte('\n')
	}
	return b.String()
}
