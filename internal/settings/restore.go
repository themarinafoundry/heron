package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/themarinafoundry/heron/recipes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/tailscale/hujson"
	"howett.net/plist"
)

type RestoreAction struct {
	Description, BackupPath string
	Before, After           []byte
	ExtraBackupPath         string
	ExtraBackup             []byte
	Target, Command         string
	Args                    []string
	Keys                    int
}
type RestorePlan struct{ Actions []RestoreAction }

func (e *Engine) restoreDir(r recipes.Recipe) string {
	if r.VersionedDir.Glob == "" {
		return ""
	}
	p, err := e.resolve(r.VersionedDir.Glob, "")
	if err != nil {
		return ""
	}
	xs, _ := filepath.Glob(p)
	sort.Slice(xs, func(i, j int) bool { return versionLess(xs[i], xs[j]) })
	if len(xs) == 0 {
		return ""
	}
	return xs[len(xs)-1]
}
func (e *Engine) restoreSafe(r recipes.Recipe, p, dir string) bool {
	if e.Policy.NeverRead(p) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		for parent := filepath.Dir(p); parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
			if actual, er := filepath.EvalSymlinks(parent); er == nil {
				rel, _ := filepath.Rel(parent, p)
				resolved = filepath.Join(actual, rel)
				break
			}
		}
	}
	if resolved != "" && e.Policy.NeverRead(resolved) {
		return false
	}
	for _, entry := range r.Never.Items {
		for _, pattern := range strings.Split(strings.SplitN(entry, "#", 2)[0], ",") {
			pattern = strings.TrimSpace(pattern)
			var n string
			if strings.HasPrefix(pattern, "~/") {
				n = filepath.Join(e.Home, pattern[2:])
			} else if strings.HasPrefix(pattern, "{dir}/") && dir != "" {
				n = filepath.Join(dir, pattern[6:])
			} else {
				continue
			}
			for _, candidate := range []string{p, resolved} {
				if candidate == "" {
					continue
				}
				if m, _ := filepath.Match(n, candidate); m || strings.HasPrefix(candidate, n+string(filepath.Separator)) {
					return false
				}
			}
		}
	}
	return true
}

// strips reports whether p is a recipe file saved without its comment lines.
func (e *Engine) strips(r recipes.Recipe, p, dir string) bool {
	for _, f := range r.Files {
		if q, err := e.resolve(f.Path, dir); err == nil && q == p && f.StripComments {
			return true
		}
	}
	return false
}

func (e *Engine) allowedFile(r recipes.Recipe, p, dir string) (bool, *recipes.JSON) {
	for i := range r.JSON {
		j := &r.JSON[i]
		q, err := e.resolve(j.Path, dir)
		if err == nil && q == p {
			return true, j
		}
	}
	for _, f := range r.Files {
		q, err := e.resolve(f.Path, dir)
		if err != nil {
			continue
		}
		if q == p {
			return true, nil
		}
		rel, err := filepath.Rel(q, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		rel = filepath.ToSlash(rel)
		if len(f.Include) > 0 && !Matches(rel, f.Include, f.Exclude) {
			continue
		}
		denied := false
		for _, x := range f.Exclude {
			if ok, _ := filepath.Match(x, rel); ok {
				denied = true
			}
			for parent := filepath.Dir(rel); parent != "."; parent = filepath.Dir(parent) {
				if ok, _ := filepath.Match(strings.TrimSuffix(x, "/"), parent); ok {
					denied = true
				}
			}
		}
		if !denied {
			return true, nil
		}
	}
	return false, nil
}
func atomicRestore(path string, data []byte) error {
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
		if _, err := filepath.EvalSymlinks(path); err != nil {
			return fmt.Errorf("resolve symlink %s: %w", path, err)
		}
	}
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	} else if !os.IsNotExist(err) {
		return err
	}
	mode := os.FileMode(0644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".heron-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if er := f.Close(); err == nil {
		err = er
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func pointer(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1") }
func (e *Engine) mergeJSON(local, repo []byte, source string, ex map[string]bool, j *recipes.JSON) ([]byte, int, error) {
	rv, err := ParseJSONC(repo)
	if err != nil {
		return nil, 0, err
	}
	if len(local) == 0 {
		local = []byte("{}")
	}
	lv, err := ParseJSONC(local)
	if err != nil {
		return nil, 0, err
	}
	doc, err := hujson.Parse(local)
	if err != nil {
		return nil, 0, err
	}
	count := 0
	var eligible func(any, string) bool
	eligible = func(v any, key string) bool {
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			for k, x := range m {
				n := k
				if key != "" {
					n = key + "." + k
				}
				if eligible(x, n) {
					return true
				}
			}
			return false
		}
		if key == "" {
			key = "[root]"
		}
		if ex[ExclusionID(source, key)] || (j != nil && !Matches(key, j.Include, j.Exclude)) {
			return false
		}
		blocked, _ := e.Policy.Check(key, v)
		return !blocked
	}
	var merge func(any, any, string, string) error
	merge = func(v, cur any, key, path string) error {
		if !eligible(v, key) {
			return nil
		}
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			cm, ok := cur.(map[string]any)
			if !ok {
				cm = map[string]any{}
				if path == "" {
					return fmt.Errorf("cannot merge object into non-object root")
				}
				op, _ := json.Marshal([]any{map[string]any{"op": "add", "path": path, "value": cm}})
				if err := doc.Patch(op); err != nil {
					return err
				}
			}
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				n := k
				if key != "" {
					n = key + "." + k
				}
				if err := merge(m[k], cm[k], n, path+"/"+pointer(k)); err != nil {
					return err
				}
			}
			return nil
		}
		if key == "" {
			key = "[root]"
		}
		if ex[ExclusionID(source, key)] {
			return nil
		}
		if j != nil && !Matches(key, j.Include, j.Exclude) {
			return nil
		}
		if blocked, _ := e.Policy.Check(key, v); blocked {
			return nil
		}
		op, _ := json.Marshal([]any{map[string]any{"op": "add", "path": path, "value": v}})
		if err := doc.Patch(op); err != nil {
			return err
		}
		count++
		return nil
	}
	if err = merge(rv, lv, "", ""); err != nil {
		return nil, 0, err
	}
	return doc.Pack(), count, nil
}
func (e *Engine) mergeGhostty(local, repo []byte, source string, ex map[string]bool) ([]byte, int) {
	groups := map[string][]string{}
	counts := map[string]int{}
	denied := map[string]bool{}
	prefix := source + " :: "
	for id := range ex {
		if strings.HasPrefix(id, prefix) {
			key := strings.TrimPrefix(id, prefix)
			if i := strings.LastIndex(key, "["); i >= 0 && strings.HasSuffix(key, "]") {
				denied[key[:i]] = true
			}
		}
	}
	for _, line := range strings.Split(string(repo), "\n") {
		t := strings.TrimSpace(line)
		parts := strings.SplitN(t, "=", 2)
		if strings.HasPrefix(t, "#") || len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		id := fmt.Sprintf("%s[%d]", k, counts[k])
		counts[k]++
		v := strings.TrimSpace(parts[1])
		if k == "" || ex[ExclusionID(source, id)] {
			denied[k] = true
			continue
		}
		if blocked, _ := e.Policy.Check(id, v); blocked {
			denied[k] = true
			continue
		}
		groups[k] = append(groups[k], line)
	}
	for k := range denied {
		delete(groups, k)
	}
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(string(local), "\n") {
		t := strings.TrimSpace(line)
		p := strings.SplitN(t, "=", 2)
		if !strings.HasPrefix(t, "#") && len(p) == 2 {
			k := strings.TrimSpace(p[0])
			if v, ok := groups[k]; ok {
				if !seen[k] {
					out = append(out, v...)
					seen[k] = true
				}
				continue
			}
		}
		out = append(out, line)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !seen[k] {
			out = append(out, groups[k]...)
		}
	}
	return []byte(strings.Join(out, "\n")), len(keys)
}
func sqlIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func sqlLiteral(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "NULL", nil
	case string:
		return "'" + strings.ReplaceAll(x, "'", "''") + "'", nil
	case float64:
		return fmt.Sprint(x), nil
	case json.Number:
		return x.String(), nil
	default:
		return "", fmt.Errorf("unsupported sqlite value %T", v)
	}
}

// PlanRestore reads and validates all inputs before any local changes.
func (e *Engine) PlanRestore(r recipes.Recipe) (RestorePlan, error) {
	var plan RestorePlan
	if e.Policy == nil {
		return plan, fmt.Errorf("policy required")
	}
	base := filepath.Join(e.Config, "settings", filepath.Base(r.Cask))
	ex, err := ReadExclusions(filepath.Join(base, "exclude.txt"))
	if err != nil {
		return plan, err
	}
	dir := e.restoreDir(r)
	err = filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in snapshot: %s", path)
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "exclude.txt" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		switch {
		case strings.HasPrefix(rel, "home/"):
			source := "~/" + strings.TrimPrefix(rel, "home/")
			target, err := e.resolve(source, "")
			if err != nil {
				return err
			}
			if dir != "" && r.VersionedDir.Glob != "" {
				glob, er := e.resolve(r.VersionedDir.Glob, "")
				if er == nil {
					for parent := target; parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
						if match, _ := filepath.Match(glob, parent); match {
							relative, _ := filepath.Rel(parent, target)
							target = filepath.Join(dir, relative)
							break
						}
					}
				}
			}
			ok, j := e.allowedFile(r, target, dir)
			if !ok || !e.restoreSafe(r, target, dir) {
				return nil
			}
			before, err := os.ReadFile(target)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			if j != nil && j.Guard.Key != "" {
				if len(before) == 0 {
					return fmt.Errorf("%s does not exist yet; open the app once, quit it, then restore", source)
				}
				v, er := ParseJSONC(before)
				if er != nil {
					return er
				}
				m, ok := v.(map[string]any)
				if !ok || fmt.Sprint(m[j.Guard.Key]) != fmt.Sprint(j.Guard.Equals) {
					return fmt.Errorf("%s: guard mismatch", source)
				}
			}
			after := data
			keys := 1
			if _, er := ParseJSONC(data); er == nil {
				after, keys, err = e.mergeJSON(before, data, source, ex, j)
				if err != nil {
					return fmt.Errorf("%s: %w", source, err)
				}
			} else if strings.EqualFold(filepath.Ext(target), ".json") || strings.EqualFold(filepath.Ext(target), ".jsonc") {
				return fmt.Errorf("%s: invalid JSON: %w", source, er)
			} else if strings.EqualFold(filepath.Base(r.Cask), "ghostty") && strings.Contains(string(data), "=") {
				after, keys = e.mergeGhostty(before, data, source, ex)
			} else {
				if ex[ExclusionID(source, "[file]")] {
					return nil
				}
				if blocked, _ := fileBlocked(e.Policy, data); blocked {
					return nil
				}
				after = data
			}
			if len(before) > 0 {
				old, err1 := ParseJSONC(before)
				newValue, err2 := ParseJSONC(after)
				if err1 == nil && err2 == nil && reflect.DeepEqual(old, newValue) {
					return nil
				}
			}
			if e.strips(r, target, dir) && string(StripComments(before)) == string(after) {
				return nil // the same file apart from comments heron leaves out
			}
			if keys > 0 && string(before) != string(after) {
				plan.Actions = append(plan.Actions, RestoreAction{Description: source, BackupPath: rel, Before: before, After: after, Target: target, Keys: keys})
			}
		case strings.HasPrefix(rel, "defaults/") && strings.HasSuffix(rel, ".plist"):
			domain := strings.TrimSuffix(strings.TrimPrefix(rel, "defaults/"), ".plist")
			var recipe *recipes.Defaults
			for i := range r.Defaults {
				if r.Defaults[i].Domain == domain {
					recipe = &r.Defaults[i]
					break
				}
			}
			if recipe == nil {
				return nil
			}
			if e.Runner == nil {
				return fmt.Errorf("runner unavailable")
			}
			before, err := e.Runner.Run("defaults", "export", domain, "-")
			if err != nil {
				return fmt.Errorf("%s: %w", domain, err)
			}
			var local, repo map[string]any
			if _, err = plist.Unmarshal(before, &local); err != nil {
				return err
			}
			if _, err = plist.Unmarshal(data, &repo); err != nil {
				return err
			}
			keys := 0
			for k, v := range repo {
				if !Matches(k, recipe.Include, recipe.Exclude) || ex[ExclusionID(domain, k)] {
					continue
				}
				if blocked, _ := e.Policy.Check(k, v); blocked {
					continue
				}
				if old, ok := local[k]; ok && reflect.DeepEqual(old, v) {
					continue // already this value
				}
				local[k] = v
				keys++
			}
			if keys == 0 {
				return nil
			}
			after, err := plist.MarshalIndent(local, plist.XMLFormat, "  ")
			if err != nil {
				return err
			}
			plan.Actions = append(plan.Actions, RestoreAction{Description: "defaults " + domain, BackupPath: rel, Before: before, After: after, Command: "defaults", Args: []string{"import", domain}, Keys: keys})
		case strings.HasPrefix(rel, "sqlite/") && strings.HasSuffix(rel, ".json"):
			source := "~/" + strings.TrimSuffix(strings.TrimPrefix(rel, "sqlite/"), ".json")
			target, err := e.resolve(source, "")
			if err != nil {
				return err
			}
			if !e.restoreSafe(r, target, dir) {
				return nil
			}
			var recipe *recipes.SQLite
			for i := range r.SQLite {
				p, er := e.resolve(r.SQLite[i].Path, dir)
				if er == nil && p == target {
					recipe = &r.SQLite[i]
					break
				}
			}
			if recipe == nil {
				return nil
			}
			var repo map[string]any
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			if err = decoder.Decode(&repo); err != nil {
				return err
			}
			var assignments, cols []string
			for _, k := range recipe.Columns {
				v, ok := repo[k]
				if !ok || ex[ExclusionID(source, k)] {
					continue
				}
				if blocked, _ := e.Policy.Check(k, v); blocked {
					continue
				}
				literal, er := sqlLiteral(v)
				if er != nil {
					return er
				}
				assignments = append(assignments, sqlIdent(k)+"="+literal)
				cols = append(cols, sqlIdent(k))
			}
			if len(cols) == 0 {
				return nil
			}
			before, err := e.Runner.Run("sqlite3", "-readonly", "-json", target, "select "+strings.Join(cols, ",")+" from "+sqlIdent(recipe.Table)+" where "+recipe.Where)
			if err != nil {
				return err
			}
			database, err := os.ReadFile(target)
			if err != nil {
				return err
			}
			if !json.Valid(before) {
				return fmt.Errorf("%s: invalid sqlite backup", source)
			}
			plan.Actions = append(plan.Actions, RestoreAction{Description: "sqlite " + source + " (" + strings.Join(cols, ",") + ")", BackupPath: rel, Before: before, ExtraBackupPath: filepath.Join("home", strings.TrimPrefix(source, "~/")), ExtraBackup: database, Command: "sqlite3", Args: []string{target, "UPDATE " + sqlIdent(recipe.Table) + " SET " + strings.Join(assignments, ",") + " WHERE " + recipe.Where}, Keys: len(cols)})
		case rel == "extensions.txt":
			if len(r.Extensions) == 0 {
				return nil
			}
			x := r.Extensions[0]
			bin := strings.TrimSuffix(x.List, " --list-extensions")
			if bin == x.List {
				return fmt.Errorf("unsupported extensions command")
			}
			current, err := e.Runner.Run(bin, "--list-extensions")
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			have := map[string]bool{}
			for _, s := range strings.Split(string(current), "\n") {
				have[strings.TrimSpace(s)] = true
			}
			for _, id := range strings.Split(string(data), "\n") {
				id = strings.TrimSpace(id)
				if id == "" || have[id] || ex[ExclusionID("extensions", id)] {
					continue
				}
				if blocked, _ := e.Policy.Check(id, id); blocked {
					continue
				}
				plan.Actions = append(plan.Actions, RestoreAction{Description: "extension " + id, Command: bin, Args: []string{"--install-extension", id}, Keys: 1})
			}
		default:
			return fmt.Errorf("unknown snapshot file %s", rel)
		}
		return nil
	})
	return plan, err
}

// ApplyRestore creates every backup before applying any action.
func (e *Engine) ApplyRestore(r recipes.Recipe, state string, plan RestorePlan, backupReady func(string)) (string, error) {
	base := filepath.Join(state, "backups", filepath.Base(r.Cask), time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	for _, a := range plan.Actions {
		if a.BackupPath == "" || a.Before == nil {
			continue
		}
		p := filepath.Join(base, a.BackupPath)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			return "", err
		}
		if err := os.WriteFile(p, a.Before, 0600); err != nil {
			return "", err
		}
		if a.ExtraBackupPath != "" {
			p = filepath.Join(base, a.ExtraBackupPath)
			if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
				return "", err
			}
			if err := os.WriteFile(p, a.ExtraBackup, 0600); err != nil {
				return "", err
			}
		}
	}
	if backupReady != nil {
		backupReady(base)
	}
	for _, a := range plan.Actions {
		if a.Target != "" {
			if err := atomicRestore(a.Target, a.After); err != nil {
				return base, err
			}
			continue
		}
		if a.Command == "defaults" {
			f, err := os.CreateTemp("", "heron-defaults-*.plist")
			if err != nil {
				return base, err
			}
			name := f.Name()
			_, err = f.Write(a.After)
			if er := f.Close(); err == nil {
				err = er
			}
			if err == nil {
				_, err = e.Runner.Run(a.Command, append(a.Args, name)...)
			}
			os.Remove(name)
			if err != nil {
				return base, err
			}
		} else {
			if _, err := e.Runner.Run(a.Command, a.Args...); err != nil {
				return base, err
			}
		}
	}
	return base, nil
}
