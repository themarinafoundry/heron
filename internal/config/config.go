package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Paths struct{ Config, State string }

func Get() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}
	c, s := os.Getenv("HERON_CONFIG_DIR"), os.Getenv("HERON_STATE_DIR")
	if c == "" {
		c = filepath.Join(home, ".config", "heron")
	}
	if s == "" {
		s = filepath.Join(home, ".local", "state", "heron")
	}
	p := Paths{c, s}
	if old, err := p.migrateManifest(); err != nil {
		return p, err
	} else if old != "" {
		fmt.Fprintf(os.Stderr, "heron: renamed %s to heron.txt in %s\n", old, c)
	}
	return p, nil
}

// migrateManifest renames the manifest's earlier names (baton.txt, apps.txt) to
// heron.txt and returns the old name. It never overwrites an existing heron.txt.
func (p Paths) migrateManifest() (string, error) {
	if _, err := os.Lstat(p.Manifest()); err == nil {
		return "", nil
	}
	for _, name := range []string{"baton.txt", "apps.txt"} {
		old := filepath.Join(p.Config, name)
		if _, err := os.Stat(old); err != nil {
			continue
		}
		if err := os.Rename(old, p.Manifest()); err != nil {
			return "", fmt.Errorf("rename %s to heron.txt: %w", name, err)
		}
		return name, nil
	}
	return "", nil
}
func (p Paths) Manifest() string { return filepath.Join(p.Config, "heron.txt") }
func (p Paths) Machine() string {
	h, _ := os.Hostname()
	return filepath.Join(p.Config, "machines", strings.Split(h, ".")[0]+".txt")
}
func Lines(path string) (map[string]bool, error) {
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return map[string]bool{}, nil
	}
	if e != nil {
		return nil, e
	}
	m := map[string]bool{}
	for _, s := range strings.Split(string(b), "\n") {
		s = strings.TrimSpace(s)
		if s != "" && !strings.HasPrefix(s, "#") {
			m[s] = true
		}
	}
	return m, nil
}
