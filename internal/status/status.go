package status

import (
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"path/filepath"
	"strings"
)

type Item struct {
	manifest.Entry
	Status     string `json:"status"`
	Prediction string `json:"prediction,omitempty"`
}

func Same(a, b string) bool {
	return strings.EqualFold(a, b) || strings.EqualFold(filepath.Base(a), filepath.Base(b))
}
func names(r brew.Runner, bin string, args ...string) ([]string, error) {
	b, e := r.Run(bin, args...)
	if e != nil {
		return nil, fmt.Errorf("brew %s: %w", strings.Join(args, " "), e)
	}
	return strings.Fields(string(b)), nil
}
func contains(list []string, name string) bool {
	for _, x := range list {
		if Same(x, name) {
			return true
		}
	}
	return false
}
func Drift(r brew.Runner, bin string, entries []manifest.Entry) ([]manifest.Entry, error) {
	var out []manifest.Entry
	for _, k := range []string{"brew", "cask"} {
		args := []string{"leaves", "--installed-on-request"}
		if k == "cask" {
			args = []string{"list", "--cask"}
		}
		list, e := names(r, bin, args...)
		if e != nil {
			return nil, e
		}
		for _, n := range list {
			found := false
			for _, x := range entries {
				if x.Kind == k && Same(x.Name, n) {
					found = true
					break
				}
			}
			if !found {
				out = append(out, manifest.Entry{Kind: k, Name: n})
			}
		}
	}
	return out, nil
}
func Plan(r brew.Runner, bin string, entries []manifest.Entry, trust brew.Trust, apps []scan.App) ([]Item, error) {
	formula, e := names(r, bin, "list", "--formula")
	if e != nil {
		return nil, e
	}
	casks, e := names(r, bin, "list", "--cask")
	if e != nil {
		return nil, e
	}
	taps, e := names(r, bin, "tap")
	if e != nil {
		return nil, e
	}
	var out []Item
	for _, x := range entries {
		i := Item{Entry: x, Status: "unknown"}
		switch x.Kind {
		case "tap":
			switch {
			case !trust.Trusted(x):
				i.Status = "needs trust"
			case containsTap(taps, x.Name):
				i.Status = "trusted"
			default:
				i.Status = "trusted, not tapped yet"
			}
		case "brew", "cask":
			list := formula
			if x.Kind == "cask" {
				list = casks
			}
			if contains(list, x.Name) {
				i.Status = "installed"
			} else {
				i.Status = "missing"
				if x.Kind == "cask" {
					for _, a := range apps {
						if a.Cask != nil && Same(a.Cask.Token, x.Name) {
							i.Status = "installed outside Homebrew"
							i.Prediction = a.Prediction
							break
						}
					}
				}
				// brew bundle taps it from the tap line (and brew install of a fully qualified
				// name taps automatically), so only trust can block a missing entry.
				if i.Status == "missing" && !trust.Trusted(x) {
					i.Status = "blocked (tap not trusted)"
				}
			}
		}
		out = append(out, i)
	}
	return out, nil
}

func containsTap(taps []string, name string) bool {
	for _, tap := range taps {
		if strings.EqualFold(tap, name) {
			return true
		}
	}
	return false
}
