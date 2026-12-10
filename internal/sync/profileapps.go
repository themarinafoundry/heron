package sync

import (
	"fmt"
	"strings"

	"github.com/themarinafoundry/heron/internal/manifest"
)

// EditProfileApps changes an inactive profile's app list, preserving its order,
// comments, settings and other data. Inputs are manifest lines; identity is kind/name.
// The active profile must be edited through heron.txt, which AutoSync packs.
func (e *Engine) EditProfileApps(name string, add, remove []string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	if name == e.Profile() {
		return fmt.Errorf("edit the active profile through heron.txt")
	}
	identity := func(line string) (string, error) {
		es, err := manifest.Parse(strings.NewReader(line), "profile "+name)
		if err != nil {
			return "", err
		}
		if len(es) != 1 {
			return "", fmt.Errorf("expected one app line: %q", line)
		}
		return es[0].Kind + ":" + es[0].Name, nil
	}
	drops := map[string]bool{}
	for _, line := range remove {
		key, err := identity(line)
		if err != nil {
			return err
		}
		drops[key] = true
	}
	keys := make([]string, len(add))
	for i, line := range add {
		key, err := identity(line)
		if err != nil {
			return err
		}
		keys[i] = key
	}
	b, err := e.readProfile(name)
	if err != nil {
		return err
	}
	kept := make([]string, 0, len(b.Apps)+len(add))
	seen := map[string]bool{}
	for _, line := range b.Apps {
		key, err := identity(line)
		if err != nil {
			// Blank lines and comments are part of the profile's formatting.
			if s := strings.TrimSpace(line); s != "" && !strings.HasPrefix(s, "#") {
				return err
			}
			kept = append(kept, line)
			continue
		}
		if !drops[key] && !seen[key] {
			kept = append(kept, line)
			seen[key] = true
		}
	}
	for i, line := range add {
		if !seen[keys[i]] {
			kept = append(kept, line)
			seen[keys[i]] = true
		}
	}
	b.Apps = kept
	if err = e.writeProfile(name, b); err != nil {
		return err
	}
	return e.AutoSync("edit profile " + name + " apps")
}
