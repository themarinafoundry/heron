// Package policy enforces the sensitive-data rules on settings values and paths.
package policy

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
	policydata "github.com/themarinafoundry/heron/policy"
)

type rule struct {
	name string
	re   *regexp.Regexp
}
type Policy struct {
	names, values []rule
	paths         []string
	home          string
}
type document struct {
	Schema int `toml:"schema"`
	Names  struct {
		Secret   []string `toml:"secret"`
		Identity []string `toml:"identity"`
		Personal []string `toml:"personal"`
	} `toml:"names"`
	Values struct {
		Patterns []struct {
			Name string `toml:"name"`
			Re   string `toml:"re"`
		} `toml:"patterns"`
	} `toml:"values"`
	Paths struct {
		Never []string `toml:"never"`
	} `toml:"paths"`
}

func New(home string) (*Policy, error) { return Compile(policydata.Sensitive, home) }
func Compile(data []byte, home string) (*Policy, error) {
	var d document
	md, err := toml.Decode(string(data), &d)
	if err != nil {
		return nil, err
	}
	if len(md.Undecoded()) != 0 {
		return nil, fmt.Errorf("unknown policy fields: %v", md.Undecoded())
	}
	if d.Schema != 1 {
		return nil, fmt.Errorf("unsupported policy schema %d", d.Schema)
	}
	p := &Policy{home: filepath.Clean(home)}
	add := func(dst *[]rule, name, pattern string) error {
		re, e := regexp.Compile(pattern)
		if e != nil {
			return fmt.Errorf("%s: %w", name, e)
		}
		*dst = append(*dst, rule{name, re})
		return nil
	}
	for _, group := range []struct {
		name     string
		patterns []string
	}{{"secret", d.Names.Secret}, {"identity", d.Names.Identity}, {"personal", d.Names.Personal}} {
		for _, pattern := range group.patterns {
			if err := add(&p.names, group.name+": "+pattern, pattern); err != nil {
				return nil, err
			}
		}
	}
	for _, v := range d.Values.Patterns {
		if err := add(&p.values, v.Name, v.Re); err != nil {
			return nil, err
		}
	}
	for _, path := range d.Paths.Never {
		if !strings.HasPrefix(path, "~/") {
			return nil, fmt.Errorf("invalid never-read path %q", path)
		}
		p.paths = append(p.paths, filepath.Join(p.home, path[2:]))
	}
	return p, nil
}

// NeverRead checks the path and its resolved ancestors to prevent symlink escapes.
func (p *Policy) NeverRead(path string) bool {
	if strings.HasPrefix(path, "~/") {
		path = filepath.Join(p.home, path[2:])
	}
	path = filepath.Clean(path)
	paths := []string{path}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		paths = append(paths, resolved)
	}
	for _, candidate := range paths {
		for _, n := range p.paths {
			patterns := []string{n}
			if resolved, err := filepath.EvalSymlinks(n); err == nil {
				patterns = append(patterns, resolved)
			}
			for _, pattern := range patterns {
				if candidate == pattern || strings.HasPrefix(candidate, pattern+string(filepath.Separator)) {
					return true
				}
			}
		}
	}
	return false
}
func (p *Policy) Check(keyPath string, value any) (bool, string) {
	// Booleans are exempt; numeric values are exempt only from secret-name rules.
	_, boolean := value.(bool)
	_, numberJSON := value.(json.Number)
	numeric := numberJSON
	switch value.(type) {
	case float64, float32, int, int64, int32, uint, uint64:
		numeric = true
	}
	if !boolean && value != nil {
		for _, name := range strings.Split(keyPath, ".") {
			for _, r := range p.names {
				if !(numeric && strings.HasPrefix(r.name, "secret: ")) && r.re.MatchString(name) {
					return true, r.name
				}
			}
		}
	}
	switch v := value.(type) {
	case string:
		for _, r := range p.values {
			if r.re.MatchString(v) {
				return true, r.name
			}
		}
	case []byte:
		return p.Check(keyPath, string(v))
	case map[string]any:
		for k, x := range v {
			if blocked, rule := p.Check(keyPath+"."+k, x); blocked {
				return true, rule
			}
		}
	case []any:
		for _, x := range v {
			if blocked, rule := p.Check(keyPath, x); blocked {
				return true, rule
			}
		}
	}
	return false, ""
}
