package settings

import (
	"encoding/json"
	"fmt"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"howett.net/plist"
)

type Section struct {
	Source, Kind, Path string
	Items              []Item
	Data               []byte
}
type Snapshot struct {
	Sections  []Section
	Installed bool
}

type Change struct {
	Key, Local, Repo string
	Kind             byte
	Blocked          bool
}
type SectionDiff struct {
	Source  string
	Changes []Change
	Warning string
}

func sectionPath(source, kind string) string {
	switch kind {
	case "defaults":
		return filepath.Join("defaults", source+".plist")
	case "sqlite":
		return filepath.Join("sqlite", strings.TrimPrefix(source, "~/")+".json")
	case "extensions":
		return "extensions.txt"
	default:
		return filepath.Join("home", strings.TrimPrefix(source, "~/"))
	}
}
func jsonBytes(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	return append(b, '\n'), err
}

// filteredJSON preserves original object structure, including literal dots in keys.
func filteredJSON(v any, key string, allowed map[string]any) (any, bool, bool) {
	if m, ok := v.(map[string]any); ok && len(m) > 0 {
		out := map[string]any{}
		all := true
		for k, x := range m {
			next := k
			if key != "" {
				next = key + "." + k
			}
			y, keep, full := filteredJSON(x, next, allowed)
			if keep {
				out[k] = y
			}
			all = all && full
		}
		return out, len(out) > 0, all
	}
	if key == "" {
		key = "[root]"
	}
	x, ok := allowed[key]
	if !ok {
		return nil, false, false
	}
	return x, true, reflect.DeepEqual(v, x)
}

func (e *Engine) Snapshot(r recipes.Recipe) (Snapshot, []string, error) {
	items, warnings, err := e.InspectWithWarnings(r)
	if err != nil {
		return Snapshot{}, warnings, err
	}
	snap := Snapshot{Installed: len(items) > 0 || (r.CustomNoCask && e.Installed(r))}
	indexes := map[string]int{}
	for _, it := range items {
		if it.Excluded {
			it.Value = nil
			it.Display = ""
		}
		id := it.Kind + "\x00" + it.Source
		i, ok := indexes[id]
		if !ok {
			i = len(snap.Sections)
			indexes[id] = i
			snap.Sections = append(snap.Sections, Section{Source: it.Source, Kind: it.Kind, Path: sectionPath(it.Source, it.Kind)})
		}
		snap.Sections[i].Items = append(snap.Sections[i].Items, it)
	}
	for i := range snap.Sections {
		s := &snap.Sections[i]
		allowed := map[string]any{}
		for _, it := range s.Items {
			if !it.Blocked && !it.Excluded {
				allowed[it.Key] = it.Value
			}
		}
		if len(allowed) == 0 {
			// A whole file with a secret in it is left out; say so rather than skip silently.
			for _, it := range s.Items {
				if s.Kind == "file" && it.Blocked && !it.Excluded {
					warnings = append(warnings, fmt.Sprintf("%s not saved: it contains a secret (%s), and heron never syncs secrets. Move that line to a file heron doesn't sync, such as ~/.zshrc.local, and source it", s.Source, strings.TrimPrefix(it.Rule, "policy: ")))
					break
				}
			}
			continue
		}
		switch s.Kind {
		case "defaults":
			s.Data, err = plist.MarshalIndent(allowed, plist.XMLFormat, "  ")
		case "sqlite":
			s.Data, err = jsonBytes(allowed)
		case "extensions":
			keys := make([]string, 0, len(allowed))
			for k := range allowed {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			s.Data = []byte(strings.Join(keys, "\n") + "\n")
		case "file":
			s.Data = []byte(allowed["[file]"].(string))
		case "json":
			var b []byte
			b, err = os.ReadFile(filepath.Join(e.Home, strings.TrimPrefix(s.Source, "~/")))
			if err != nil {
				break
			}
			var v any
			v, err = ParseJSONC(b)
			if err != nil {
				break
			}
			var filtered any
			var full bool
			filtered, _, full = filteredJSON(v, "", allowed)
			if full && (!json.Valid(b) || strings.EqualFold(filepath.Ext(s.Source), ".jsonc")) {
				s.Data = b
			} else {
				s.Data, err = jsonBytes(filtered)
			}
		case "ghostty":
			var b []byte
			b, err = os.ReadFile(filepath.Join(e.Home, strings.TrimPrefix(s.Source, "~/")))
			if err != nil {
				break
			}
			counts := map[string]int{}
			var lines []string
			for _, line := range strings.Split(string(b), "\n") {
				trimmed := strings.TrimSpace(line)
				parts := strings.SplitN(trimmed, "=", 2)
				if strings.HasPrefix(trimmed, "#") || len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
					lines = append(lines, line)
					continue
				}
				k := strings.TrimSpace(parts[0])
				id := fmt.Sprintf("%s[%d]", k, counts[k])
				counts[k]++
				if v, ok := allowed[id]; ok && v == strings.TrimSpace(parts[1]) {
					lines = append(lines, line)
				}
			}
			s.Data = []byte(strings.Join(lines, "\n"))
		}
		if err != nil {
			return Snapshot{}, warnings, fmt.Errorf("%s: %w", s.Source, err)
		}
	}
	sort.Slice(snap.Sections, func(i, j int) bool { return snap.Sections[i].Path < snap.Sections[j].Path })
	return snap, warnings, nil
}

// SnapshotChanges returns paths to write and stale paths to remove, without modifying disk.
// A saved file is removed only when this Mac has its source and every part of it is
// excluded. A file this Mac doesn't have, or can't save (it holds a secret), stays: a new
// Mac capturing must never wipe settings another Mac saved.
func SnapshotChanges(dir string, snap Snapshot) (writes, removes []string, err error) {
	wanted, removable := map[string]bool{}, map[string]bool{}
	for _, s := range snap.Sections {
		if s.Data != nil {
			wanted[s.Path] = true
			writes = append(writes, s.Path)
			continue
		}
		excluded := len(s.Items) > 0
		for _, it := range s.Items {
			// Single keys that hold a secret are never saved, so they leave nothing to keep.
			// A whole file with a secret keeps its saved copy until the secret moves out.
			if !it.Excluded && (!it.Blocked || it.Key == "[file]") {
				excluded = false
			}
		}
		removable[s.Path] = excluded
	}
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
		if os.IsNotExist(walkErr) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if p == dir {
			return nil
		}
		rel, e := filepath.Rel(dir, p)
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in snapshot: %s", p)
		}
		if !d.IsDir() && rel != "exclude.txt" && !wanted[rel] && removable[rel] {
			removes = append(removes, rel)
		}
		return nil
	})
	sort.Strings(writes)
	sort.Strings(removes)
	return
}
func WriteSnapshot(dir string, snap Snapshot) error {
	_, removes, err := SnapshotChanges(dir, snap)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for _, s := range snap.Sections {
		if s.Data == nil {
			continue
		}
		p := filepath.Join(dir, s.Path)
		if err = os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return err
		}
		f, er := os.CreateTemp(filepath.Dir(p), ".heron-*")
		if er != nil {
			return er
		}
		name := f.Name()
		er = f.Chmod(0644)
		if er == nil {
			_, er = f.Write(s.Data)
		}
		if closeErr := f.Close(); er == nil {
			er = closeErr
		}
		if er == nil {
			er = os.Rename(name, p)
		}
		os.Remove(name)
		if er != nil {
			return er
		}
	}
	for _, p := range removes {
		if err = os.Remove(filepath.Join(dir, p)); err != nil {
			return err
		}
	}
	return nil
}

// Diff compares the stored snapshot with current inspected settings.
func (e *Engine) Diff(r recipes.Recipe) ([]SectionDiff, error) {
	snap, _, err := e.Snapshot(r)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(e.Config, "settings", filepath.Base(r.Cask))
	excluded, err := ReadExclusions(filepath.Join(dir, "exclude.txt"))
	if err != nil {
		return nil, err
	}
	local := map[string]map[string]Item{}
	repo := map[string]map[string]Item{}
	warnings := map[string]bool{}
	for _, s := range snap.Sections {
		if local[s.Source] == nil {
			local[s.Source] = map[string]Item{}
		}
		for _, it := range s.Items {
			if !it.Excluded {
				local[s.Source][it.Key] = it
			}
		}
	}
	add := func(source, key string, v any) {
		if excluded[ExclusionID(source, key)] {
			return
		}
		blocked, rule := e.Policy.Check(key, v)
		display := "[masked]"
		if blocked {
			warnings[source] = true
		} else {
			b, _ := json.Marshal(v)
			display = string(b)
		}
		if repo[source] == nil {
			repo[source] = map[string]Item{}
		}
		repo[source][key] = Item{Key: key, Display: display, Blocked: blocked, Rule: rule}
	}
	var flatten func(string, string, any)
	flatten = func(source, key string, v any) {
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			for k, x := range m {
				n := k
				if key != "" {
					n = key + "." + k
				}
				flatten(source, n, x)
			}
			return
		}
		if key == "" {
			key = "[root]"
		}
		add(source, key, v)
	}
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
		if os.IsNotExist(walkErr) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in snapshot: %s", p)
		}
		if d.IsDir() {
			return nil
		}
		rel, er := filepath.Rel(dir, p)
		if er != nil {
			return er
		}
		rel = filepath.ToSlash(rel)
		if rel == "exclude.txt" {
			return nil
		}
		b, er := os.ReadFile(p)
		if er != nil {
			return er
		}
		var source, kind string
		switch {
		case rel == "extensions.txt":
			source = "extensions"
			kind = "extensions"
		case strings.HasPrefix(rel, "home/"):
			source = "~/" + strings.TrimPrefix(rel, "home/")
			kind = "file"
		case strings.HasPrefix(rel, "sqlite/") && strings.HasSuffix(rel, ".json"):
			source = "~/" + strings.TrimSuffix(strings.TrimPrefix(rel, "sqlite/"), ".json")
			kind = "sqlite"
		case strings.HasPrefix(rel, "defaults/") && strings.HasSuffix(rel, ".plist"):
			source = strings.TrimSuffix(strings.TrimPrefix(rel, "defaults/"), ".plist")
			kind = "defaults"
		default:
			return fmt.Errorf("unknown snapshot file %s", rel)
		}
		switch kind {
		case "extensions":
			for _, v := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if v != "" {
					add(source, v, v)
				}
			}
		case "defaults":
			var m map[string]any
			if _, er = plist.Unmarshal(b, &m); er != nil {
				return fmt.Errorf("%s: %w", rel, er)
			}
			for k, v := range m {
				add(source, k, v)
			}
		case "sqlite":
			var m map[string]any
			if er = json.Unmarshal(b, &m); er != nil {
				return fmt.Errorf("%s: %w", rel, er)
			}
			for k, v := range m {
				add(source, k, v)
			}
		default:
			if v, e2 := ParseJSONC(b); e2 == nil {
				flatten(source, "", v)
				return nil
			} else if strings.EqualFold(filepath.Ext(rel), ".json") || strings.EqualFold(filepath.Ext(rel), ".jsonc") {
				return fmt.Errorf("%s: %w", rel, e2)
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
					if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
						continue
					}
					k := strings.TrimSpace(parts[0])
					id := fmt.Sprintf("%s[%d]", k, counts[k])
					counts[k]++
					add(source, id, strings.TrimSpace(parts[1]))
					found = true
				}
				if found {
					return nil
				}
			}
			blocked, _ := e.Policy.Check("", string(b))
			if !blocked {
				for _, line := range strings.Split(string(b), "\n") {
					parts := strings.SplitN(line, "=", 2)
					if len(parts) == 2 {
						if yes, _ := e.Policy.Check(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])); yes {
							blocked = true
							break
						}
					}
				}
			}
			if blocked {
				warnings[source] = true
				if !excluded[ExclusionID(source, "[file]")] {
					if repo[source] == nil {
						repo[source] = map[string]Item{}
					}
					repo[source]["[file]"] = Item{Display: "[masked]", Blocked: true}
				}
			} else {
				add(source, "[file]", string(b))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sources := map[string]bool{}
	for s := range local {
		sources[s] = true
	}
	for s := range repo {
		sources[s] = true
	}
	var names []string
	for s := range sources {
		names = append(names, s)
	}
	sort.Strings(names)
	var result []SectionDiff
	for _, s := range names {
		section := SectionDiff{Source: s}
		if warnings[s] {
			section.Warning = "WARNING: blocked value found in repository snapshot"
		}
		keys := map[string]bool{}
		for k := range local[s] {
			keys[k] = true
		}
		for k := range repo[s] {
			keys[k] = true
		}
		var sorted []string
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			l, lok := local[s][k]
			r, rok := repo[s][k]
			c := Change{Key: k, Local: l.Display, Repo: r.Display, Blocked: l.Blocked || r.Blocked}
			if c.Blocked {
				if lok {
					c.Local = "[masked]"
				}
				if rok {
					c.Repo = "[masked]"
				}
			}
			switch {
			case !lok:
				c.Kind = '+'
			case !rok:
				c.Kind = '-'
			case c.Blocked || l.Display != r.Display:
				c.Kind = '~'
			default:
				continue
			}
			section.Changes = append(section.Changes, c)
		}
		if len(section.Changes) > 0 || section.Warning != "" {
			result = append(result, section)
		}
	}
	return result, nil
}
