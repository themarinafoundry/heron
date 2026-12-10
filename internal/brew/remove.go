package brew

import (
	"fmt"
	"strings"

	"github.com/themarinafoundry/heron/internal/manifest"
)

// WithTaps adds the tap lines that the chosen entries come from, so a Brewfile of just
// those entries still taps (and trusts) what they need.
func WithTaps(chosen, all []manifest.Entry) []manifest.Entry {
	need := map[string]bool{}
	for _, e := range chosen {
		switch {
		case e.Kind == "tap":
			need[strings.ToLower(e.Name)] = true
		case e.Kind == "brew" || e.Kind == "cask":
			if t := TapOf(e.Name); t != "" {
				need[strings.ToLower(t)] = true
			}
		}
	}
	var out []manifest.Entry
	for _, e := range all {
		if k := strings.ToLower(e.Name); e.Kind == "tap" && need[k] {
			out = append(out, e)
			delete(need, k)
		}
	}
	for _, e := range chosen {
		k := strings.ToLower(e.Name)
		if e.Kind != "tap" {
			out = append(out, e)
		} else if need[k] {
			out = append(out, e)
			delete(need, k)
		}
	}
	return out
}

// UninstallHint says how to remove an entry Homebrew doesn't manage, or "" when heron can.
func UninstallHint(e manifest.Entry) string {
	switch e.Kind {
	case "brew", "cask", "tap":
		return ""
	case "mas":
		return "remove it from Applications; App Store apps aren't uninstalled with Homebrew"
	case "vscode":
		return "code --uninstall-extension " + e.Name
	case "npm":
		return "npm uninstall -g " + e.Name
	case "cargo":
		return "cargo uninstall " + e.Name
	case "uv":
		return "uv tool uninstall " + e.Name
	case "go":
		parts := strings.Split(e.Name, "/")
		return "delete " + parts[len(parts)-1] + " from $(go env GOPATH)/bin"
	}
	return "remove it by hand"
}

// Uninstall removes a formula, cask or tap from this Mac with Homebrew, stopping its
// service first. Casks are removed without --zap, so their settings and data stay.
func Uninstall(r Runner, bin string, e manifest.Entry) error {
	switch e.Kind {
	case "brew":
		if e.Service {
			_ = r.Interactive(bin, "services", "stop", e.Name)
		}
		return r.Interactive(bin, "uninstall", "--formula", e.Name)
	case "cask":
		return r.Interactive(bin, "uninstall", "--cask", e.Name)
	case "tap":
		return r.Interactive(bin, "untap", e.Name)
	}
	return fmt.Errorf("%s %s: %s", e.Kind, e.Name, UninstallHint(e))
}
