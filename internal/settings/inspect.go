package settings

import (
	"encoding/json"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"howett.net/plist"
)

type Item struct {
	App, Source, Key, Display, Rule string
	Blocked, Excluded               bool
	Kind                            string
	Value                           any
}
type Engine struct {
	Home, Config      string
	AppRoots          []string
	installedCasks    map[string]bool
	installedFormulae map[string]bool
	Runner            brew.Runner
	Policy            *policy.Policy
}

// ExclusionID identifies an item independently of recipe section order.
func ExclusionID(source, key string) string { return source + " :: " + key }
func (e *Engine) resolve(s, dir string) (string, error) {
	if strings.HasPrefix(s, "{dir}/") {
		if dir == "" {
			return "", os.ErrNotExist
		}
		s = filepath.Join(dir, s[len("{dir}/"):])
	} else if strings.HasPrefix(s, "~/") {
		s = filepath.Join(e.Home, s[2:])
	} else {
		return "", fmt.Errorf("recipe path must start with ~/ or {dir}/")
	}
	s = filepath.Clean(s)
	rel, err := filepath.Rel(e.Home, s)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("recipe path escapes home")
	}
	if e.Policy.NeverRead(s) {
		return "", fmt.Errorf("path blocked by policy")
	}
	return s, nil
}
func (e *Engine) source(p string) string {
	rel, err := filepath.Rel(e.Home, p)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

// versionLess compares numeric runs by magnitude, then text lexically.
func versionLess(a, b string) bool {
	for len(a) > 0 && len(b) > 0 {
		da, db := unicode.IsDigit(rune(a[0])), unicode.IsDigit(rune(b[0]))
		if da && db {
			i, j := 0, 0
			for i < len(a) && a[i] >= '0' && a[i] <= '9' {
				i++
			}
			for j < len(b) && b[j] >= '0' && b[j] <= '9' {
				j++
			}
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) != len(y) {
				return len(x) < len(y)
			}
			if x != y {
				return x < y
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}
func (e *Engine) Inspect(r recipes.Recipe) ([]Item, error) {
	items, _, err := e.InspectWithWarnings(r)
	return items, err
}
func (e *Engine) InspectWithWarnings(r recipes.Recipe) ([]Item, []string, error) {
	if e.Policy == nil {
		return nil, nil, fmt.Errorf("policy required")
	}
	excluded, err := ReadExclusions(filepath.Join(e.Config, "settings", filepath.Base(r.Cask), "exclude.txt"))
	if err != nil {
		return nil, nil, err
	}
	var items []Item
	kind := ""
	var warnings []string
	warn := func(source string, err error) { warnings = append(warnings, fmt.Sprintf("%s: %v", source, err)) }
	add := func(source, key string, v any) {
		blocked, rule := e.Policy.Check(key, v)
		display := "[masked]"
		if !blocked {
			b, _ := json.Marshal(v)
			display = string(b)
		}
		if blocked {
			v = nil
		}
		items = append(items, Item{App: r.Cask, Source: source, Key: key, Display: display, Blocked: blocked, Rule: rule, Excluded: excluded[ExclusionID(source, key)], Kind: kind, Value: v})
	}
	var dir string
	if r.VersionedDir.Glob != "" {
		g, er := e.resolve(r.VersionedDir.Glob, "")
		if er == nil {
			matches, er := filepath.Glob(g)
			if er != nil {
				warn(r.VersionedDir.Glob, er)
			} else {
				sort.Slice(matches, func(i, j int) bool { return versionLess(matches[i], matches[j]) })
				if len(matches) > 0 {
					dir = matches[len(matches)-1]
				}
			}
		} else if !os.IsNotExist(er) {
			warn(r.VersionedDir.Glob, er)
		}
	}
	never := func(p string) bool {
		for _, entry := range r.Never.Items {
			entry = strings.SplitN(entry, "#", 2)[0]
			for _, pattern := range strings.Split(entry, ",") {
				pattern = strings.TrimSpace(pattern)
				if strings.HasPrefix(pattern, "~/") {
					pattern = filepath.Join(e.Home, pattern[2:])
				} else if strings.HasPrefix(pattern, "{dir}/") && dir != "" {
					pattern = filepath.Join(dir, pattern[len("{dir}/"):])
				} else {
					continue
				}
				pattern = filepath.Clean(pattern)
				patterns := []string{pattern}
				if resolved, err := filepath.EvalSymlinks(pattern); err == nil {
					patterns = append(patterns, resolved)
				}
				for _, candidate := range patterns {
					if match, _ := filepath.Match(candidate, p); match || strings.HasPrefix(p, candidate+string(filepath.Separator)) {
						return true
					}
				}
			}
		}
		return false
	}
	safe := func(p string) bool {
		if never(p) || e.Policy.NeverRead(p) {
			return false
		}
		if resolved, er := filepath.EvalSymlinks(p); er == nil && (never(resolved) || e.Policy.NeverRead(resolved)) {
			return false
		}
		return true
	}
	var flatten func(string, string, any, []string, []string)
	flatten = func(source, key string, v any, inc, exc []string) {
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				next := k
				if key != "" {
					next = key + "." + k
				}
				flatten(source, next, m[k], inc, exc)
			}
			return
		}
		if key == "" {
			key = "[root]"
		}
		if Matches(key, inc, exc) {
			add(source, key, v)
		}
	}
	kind = "json"
	for _, j := range r.JSON {
		p, er := e.resolve(j.Path, dir)
		if er != nil {
			if !os.IsNotExist(er) {
				warn(j.Path, er)
			}
			continue
		}
		if !safe(p) {
			continue
		}
		b, er := os.ReadFile(p)
		if er != nil {
			if !os.IsNotExist(er) {
				warn(j.Path, er)
			}
			continue
		}
		v, er := ParseJSONC(b)
		if er != nil {
			warn(j.Path, fmt.Errorf("invalid JSON: %w", er))
			continue
		}
		if j.Guard.Key != "" {
			m, ok := v.(map[string]any)
			if !ok || fmt.Sprint(m[j.Guard.Key]) != fmt.Sprint(j.Guard.Equals) {
				warn(j.Path, fmt.Errorf("guard mismatch"))
				continue
			}
		}
		flatten(e.source(p), "", v, j.Include, j.Exclude)
	}
	kind = "file"
	for _, f := range r.Files {
		p, er := e.resolve(f.Path, dir)
		if er != nil {
			if !os.IsNotExist(er) {
				warn(f.Path, er)
			}
			continue
		}
		if !safe(p) {
			continue
		}
		info, er := os.Stat(p)
		if er != nil {
			if !os.IsNotExist(er) {
				warn(f.Path, er)
			}
			continue
		}
		read := func(file string) {
			if !safe(file) {
				return
			}
			b, er := os.ReadFile(file)
			if er != nil {
				warn(e.source(file), er)
				return
			}
			if f.StripComments {
				b = StripComments(b)
			}
			source := e.source(file)
			if v, er := ParseJSONC(b); er == nil {
				kind = "json"
				flatten(source, "", v, []string{"*"}, nil)
				kind = "file"
				return
			} else if strings.EqualFold(filepath.Ext(file), ".json") || strings.EqualFold(filepath.Ext(file), ".jsonc") {
				warn(source, fmt.Errorf("invalid JSON: %w", er))
				return
			}
			if strings.EqualFold(filepath.Base(r.Cask), "ghostty") {
				counts := map[string]int{}
				found := false
				for _, line := range strings.Split(string(b), "\n") {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "#") {
						continue
					}
					parts := strings.SplitN(line, "=", 2)
					if len(parts) != 2 {
						continue
					}
					k := strings.TrimSpace(parts[0])
					if k == "" {
						continue
					}
					n := counts[k]
					counts[k]++
					kind = "ghostty"
					add(source, fmt.Sprintf("%s[%d]", k, n), strings.TrimSpace(parts[1]))
					kind = "file"
					found = true
				}
				if found {
					return
				}
			}
			blocked, rule := fileBlocked(e.Policy, b)
			if blocked {
				items = append(items, Item{App: r.Cask, Source: source, Key: "[file]", Display: "[masked]", Blocked: true, Rule: rule, Excluded: excluded[ExclusionID(source, "[file]")], Kind: "file"})
			} else {
				add(source, "[file]", string(b))
			}
		}
		if !info.IsDir() {
			read(p)
			continue
		}
		er = filepath.WalkDir(p, func(file string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				warn(e.source(file), walkErr)
				return nil
			}
			if file == p {
				return nil
			}
			rel, _ := filepath.Rel(p, file)
			rel = filepath.ToSlash(rel)
			if !safe(file) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				for _, x := range f.Exclude {
					if ok, _ := filepath.Match(strings.TrimSuffix(x, "/"), rel); ok {
						return filepath.SkipDir
					}
				}
				return nil
			}
			inc := f.Include
			if len(inc) == 0 {
				inc = []string{"*"}
			} // filepath.Match does not match slashes; match basename for default include.
			allowed := len(f.Include) == 0 || Matches(rel, inc, f.Exclude)
			if len(f.Include) == 0 {
				for _, x := range f.Exclude {
					if ok, _ := filepath.Match(x, rel); ok {
						allowed = false
					}
				}
			}
			if allowed {
				read(file)
			}
			return nil
		})
		if er != nil {
			warn(f.Path, er)
		}
	}
	kind = "defaults"
	for _, d := range r.Defaults {
		if e.Runner == nil {
			warn(d.Domain, fmt.Errorf("runner unavailable"))
			continue
		}
		b, er := e.Runner.Run("defaults", "export", d.Domain, "-")
		if er != nil {
			warn(d.Domain, er)
			continue
		}
		var m map[string]any
		if _, er = plist.Unmarshal(b, &m); er != nil {
			warn(d.Domain, er)
			continue
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if Matches(k, d.Include, d.Exclude) {
				add(d.Domain, k, m[k])
			}
		}
	}
	kind = "sqlite"
	for _, s := range r.SQLite {
		p, er := e.resolve(s.Path, dir)
		if er != nil {
			if !os.IsNotExist(er) {
				warn(s.Path, er)
			}
			continue
		}
		if !safe(p) {
			continue
		}
		if _, er = os.Stat(p); er != nil {
			if !os.IsNotExist(er) {
				warn(s.Path, er)
			}
			continue
		}
		if e.Runner == nil {
			warn(s.Path, fmt.Errorf("runner unavailable"))
			continue
		}
		quote := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
		b, er := e.Runner.Run("sqlite3", "-readonly", "-json", p, "pragma table_info("+quote(s.Table)+")")
		if er != nil {
			warn(s.Path, er)
			continue
		}
		var info []struct {
			Name string `json:"name"`
		}
		if er = json.Unmarshal(b, &info); er != nil {
			warn(s.Path, er)
			continue
		}
		available := map[string]bool{}
		for _, c := range info {
			available[c.Name] = true
		}
		var cols []string
		for _, c := range s.Columns {
			if available[c] {
				cols = append(cols, quote(c))
			} else {
				warn(s.Path, fmt.Errorf("column %s missing", c))
			}
		}
		if len(cols) == 0 {
			continue
		}
		q := "select " + strings.Join(cols, ",") + " from " + quote(s.Table) + " where " + s.Where
		b, er = e.Runner.Run("sqlite3", "-readonly", "-json", p, q)
		if er != nil {
			warn(s.Path, er)
			continue
		}
		var rows []map[string]any
		if er = json.Unmarshal(b, &rows); er != nil {
			warn(s.Path, er)
			continue
		}
		for _, row := range rows {
			for _, c := range s.Columns {
				if v, ok := row[c]; ok {
					add(e.source(p), c, v)
				}
			}
		}
	}
	kind = "extensions"
	for _, x := range r.Extensions {
		const suffix = " --list-extensions"
		if !strings.HasSuffix(x.List, suffix) {
			warn("extensions", fmt.Errorf("unsupported command"))
			continue
		}
		if e.Runner == nil {
			warn("extensions", fmt.Errorf("runner unavailable"))
			continue
		}
		b, er := e.Runner.Run(strings.TrimSuffix(x.List, suffix), "--list-extensions")
		if er != nil {
			if os.IsNotExist(er) {
				continue
			}
			warn("extensions", er)
			continue
		}
		for _, id := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if id != "" {
				add("extensions", id, id)
			}
		}
	}
	return items, warnings, nil
}

// StripComments drops the lines of a shell file that are only a # comment.
func StripComments(b []byte) []byte {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, "\n"))
}
