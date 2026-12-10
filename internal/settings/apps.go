package settings

import (
	"fmt"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"howett.net/plist"
)

var pidPattern = regexp.MustCompile(`(?m)\bpid\s*=\s*([0-9]+)`)

// Running reports whether lsappinfo reports a positive PID for the recipe.
func (e *Engine) Running(r recipes.Recipe) (bool, error) {
	if r.BundleID == "" {
		return false, fmt.Errorf("missing bundle ID")
	}
	if e.Runner == nil {
		return false, fmt.Errorf("runner unavailable")
	}
	b, err := e.Runner.Run("lsappinfo", "info", "-only", "pid", "-app", r.BundleID)
	if err != nil {
		return false, err
	}
	m := pidPattern.FindSubmatch(b)
	return len(m) > 1 && strings.TrimLeft(string(m[1]), "0") != "", nil
}

// LoadInstalled obtains the cask and formula lists once for a batch of Installed calls.
func (e *Engine) LoadInstalled(bin string) error {
	e.installedCasks = map[string]bool{}
	e.installedFormulae = map[string]bool{}
	if e.Runner == nil {
		return nil
	}
	if bin == "" {
		bin = "brew"
	}
	for _, list := range []struct {
		flag string
		into map[string]bool
	}{{"--cask", e.installedCasks}, {"--formula", e.installedFormulae}} {
		b, err := e.Runner.Run(bin, "list", list.flag)
		if err != nil {
			return err
		}
		for _, name := range strings.Fields(string(b)) {
			list.into[filepath.Base(name)] = true
		}
	}
	return nil
}

// Installed checks the cached cask list and application bundle identifiers.
func (e *Engine) Installed(r recipes.Recipe) bool {
	switch r.Kind() {
	case "cask":
		if e.installedCasks[filepath.Base(r.Cask)] {
			return true
		}
	case "brew":
		if e.installedFormulae[filepath.Base(r.Formula)] {
			return true
		}
	}
	if r.System {
		return true
	}
	if r.CustomNoCask {
		for _, loc := range r.CustomLocations {
			if _, err := os.Stat(filepath.Join(e.Home, strings.TrimPrefix(loc, "~/"))); err == nil {
				return true
			}
		}
	}
	if r.BundleID == "" {
		return false
	}
	roots := e.AppRoots
	if roots == nil {
		roots = []string{"/Applications", filepath.Join(e.Home, "Applications")}
	}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d == nil {
				return nil
			}
			if d.IsDir() && strings.EqualFold(filepath.Ext(path), ".app") {
				b, err := os.ReadFile(filepath.Join(path, "Contents", "Info.plist"))
				var info struct {
					BundleID string `plist:"CFBundleIdentifier"`
				}
				if err == nil {
					_, err = plist.Unmarshal(b, &info)
				}
				if err == nil && info.BundleID == r.BundleID {
					roots = nil
					return filepath.SkipAll
				}
				return filepath.SkipDir
			}
			return nil
		})
		if roots == nil {
			return true
		}
	}
	return false
}
