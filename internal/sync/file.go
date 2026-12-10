package sync

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/themarinafoundry/heron/recipes"
)

// FileVersion is the version of the export format. Import refuses any other.
const FileVersion = 1

// Bundle is the single-file form of the configuration folder: the app list, custom
// settings locations, and every captured settings file with the location it restores to.
// It carries the same data as the folder and passes the same policy checks.
type Bundle struct {
	Heron      int                      `json:"heron"`
	Exported   string                   `json:"exported,omitempty"`
	Apps       []string                 `json:"apps"`
	Machines   map[string][]string      `json:"machines,omitempty"`
	CustomApps []recipes.CustomApp      `json:"custom_apps,omitempty"`
	Settings   map[string][]BundleEntry `json:"settings,omitempty"`
	Exclude    map[string][]string      `json:"exclude,omitempty"`
}

// BundleEntry is one captured settings file. Path is where it restores to on the Mac
// (files and SQLite rows); Domain names a defaults domain.
type BundleEntry struct {
	Kind    string `json:"kind"`
	Path    string `json:"path,omitempty"`
	Domain  string `json:"domain,omitempty"`
	Content string `json:"content"`
}

const maxBundle = 64 << 20

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@+-]*$`)

// managed reports whether a path in the configuration folder is part of the export.
func managed(rel string) bool {
	base := path.Base(rel)
	if base == ".DS_Store" || strings.HasPrefix(base, ".heron-") || strings.HasPrefix(base, ".exclude-") || strings.HasSuffix(base, ".tmp") {
		return false
	}
	switch {
	case rel == "heron.txt", rel == "app-settings.toml":
		return true
	case strings.HasPrefix(rel, "machines/"):
		return strings.Count(rel, "/") == 1 && strings.HasSuffix(rel, ".txt")
	case strings.HasPrefix(rel, "settings/"):
		return strings.Count(rel, "/") >= 2
	}
	return false
}

// folder reads every exported file in the configuration folder, keyed by slash path.
func (e *Engine) folder() (map[string][]byte, error) {
	out := map[string][]byte{}
	root := e.Paths.Config
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && p == root {
				return filepath.SkipAll
			}
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !managed(rel) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: symlink is not permitted", rel)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = b
		return nil
	})
	return out, err
}

func lines(b []byte) []string {
	s := strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

func joinLines(l []string) []byte {
	if len(l) == 0 {
		return []byte{}
	}
	return []byte(strings.Join(l, "\n") + "\n")
}

// toBundle converts folder files to a bundle. Files it does not recognise are reported.
func toBundle(files map[string][]byte, home string) (Bundle, []string, error) {
	b := Bundle{Heron: FileVersion, Apps: []string{}}
	var skipped []string
	for rel, data := range files {
		if !utf8.Valid(data) {
			return b, nil, fmt.Errorf("%s: binary file is not permitted", rel)
		}
		parts := strings.SplitN(rel, "/", 3)
		switch {
		case rel == "heron.txt":
			b.Apps = lines(data)
		case rel == "app-settings.toml":
			apps, err := recipes.ParseCustom(data, home)
			if err != nil {
				return b, nil, fmt.Errorf("app-settings.toml: %w", err)
			}
			b.CustomApps = apps
		case parts[0] == "machines":
			if b.Machines == nil {
				b.Machines = map[string][]string{}
			}
			b.Machines[strings.TrimSuffix(parts[1], ".txt")] = lines(data)
		case parts[0] == "settings":
			app, inner := parts[1], parts[2]
			entry := BundleEntry{Content: string(data)}
			switch {
			case inner == "exclude.txt":
				if b.Exclude == nil {
					b.Exclude = map[string][]string{}
				}
				b.Exclude[app] = lines(data)
				continue
			case inner == "extensions.txt":
				entry.Kind = "extensions"
			case strings.HasPrefix(inner, "home/"):
				entry.Kind, entry.Path = "file", "~/"+strings.TrimPrefix(inner, "home/")
			case strings.HasPrefix(inner, "defaults/") && strings.HasSuffix(inner, ".plist") && strings.Count(inner, "/") == 1:
				entry.Kind, entry.Domain = "defaults", strings.TrimSuffix(strings.TrimPrefix(inner, "defaults/"), ".plist")
			case strings.HasPrefix(inner, "sqlite/") && strings.HasSuffix(inner, ".json"):
				entry.Kind, entry.Path = "sqlite", "~/"+strings.TrimSuffix(strings.TrimPrefix(inner, "sqlite/"), ".json")
			default:
				skipped = append(skipped, rel)
				continue
			}
			if b.Settings == nil {
				b.Settings = map[string][]BundleEntry{}
			}
			b.Settings[app] = append(b.Settings[app], entry)
		}
	}
	for _, entries := range b.Settings {
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Kind+entries[i].Path+entries[i].Domain < entries[j].Kind+entries[j].Path+entries[j].Domain
		})
	}
	sort.Strings(skipped)
	return b, skipped, nil
}

// homePath validates a "~/..." location and returns it relative to the home folder.
func homePath(p string) (string, error) {
	if !strings.HasPrefix(p, "~/") {
		return "", fmt.Errorf("%q: location must start with ~/", p)
	}
	rest := path.Clean(strings.TrimPrefix(p, "~/"))
	if rest == "." || rest == ".." || strings.HasPrefix(rest, "../") || strings.HasPrefix(rest, "/") || strings.Contains(rest, `\`) {
		return "", fmt.Errorf("%q: location must stay inside your home folder", p)
	}
	return rest, nil
}

// files converts a bundle back to folder files, validating every name and location.
func (b Bundle) files(home string) (map[string][]byte, error) {
	if b.Heron != FileVersion {
		return nil, fmt.Errorf("unsupported heron file version %d (this heron reads version %d)", b.Heron, FileVersion)
	}
	if b.Apps == nil {
		return nil, fmt.Errorf("missing the apps list")
	}
	out := map[string][]byte{}
	put := func(rel string, data []byte) error {
		if _, dup := out[rel]; dup {
			return fmt.Errorf("%s appears twice", rel)
		}
		out[rel] = data
		return nil
	}
	out["heron.txt"] = joinLines(b.Apps)
	if len(b.CustomApps) > 0 {
		var parts []string
		for _, a := range b.CustomApps {
			s, err := recipes.EncodeCustom(a)
			if err != nil {
				return nil, err
			}
			parts = append(parts, s)
		}
		data := []byte(strings.Join(parts, "\n"))
		if _, err := recipes.ParseCustom(data, home); err != nil {
			return nil, fmt.Errorf("custom_apps: %w", err)
		}
		out["app-settings.toml"] = data
	}
	for host, l := range b.Machines {
		if !safeName.MatchString(host) {
			return nil, fmt.Errorf("machine %q: invalid name", host)
		}
		out["machines/"+host+".txt"] = joinLines(l)
	}
	for app, entries := range b.Settings {
		if !safeName.MatchString(app) {
			return nil, fmt.Errorf("app %q: invalid name", app)
		}
		for _, x := range entries {
			var rel string
			switch x.Kind {
			case "file", "sqlite":
				p, err := homePath(x.Path)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", app, err)
				}
				if x.Kind == "file" {
					rel = "settings/" + app + "/home/" + p
				} else {
					rel = "settings/" + app + "/sqlite/" + p + ".json"
				}
			case "defaults":
				if !safeName.MatchString(x.Domain) {
					return nil, fmt.Errorf("%s: invalid defaults domain %q", app, x.Domain)
				}
				rel = "settings/" + app + "/defaults/" + x.Domain + ".plist"
			case "extensions":
				rel = "settings/" + app + "/extensions.txt"
			default:
				return nil, fmt.Errorf("%s: unknown kind %q", app, x.Kind)
			}
			if err := put(rel, []byte(x.Content)); err != nil {
				return nil, err
			}
		}
	}
	for app, l := range b.Exclude {
		if !safeName.MatchString(app) {
			return nil, fmt.Errorf("app %q: invalid name", app)
		}
		if err := put("settings/"+app+"/exclude.txt", joinLines(l)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// screen applies the commit policy to every file, and refuses never-read locations.
func (e *Engine) screen(files map[string][]byte) error {
	var issues []string
	for rel, data := range files {
		issues = append(issues, e.checkFile(rel, data)...)
		if strings.HasPrefix(rel, "settings/") {
			parts := strings.SplitN(rel, "/", 4)
			if len(parts) == 4 && (parts[2] == "home" || parts[2] == "sqlite") {
				loc := "~/" + parts[3]
				if parts[2] == "sqlite" {
					loc = strings.TrimSuffix(loc, ".json")
				}
				if e.Policy.NeverRead(loc) {
					issues = append(issues, rel+": location is never synced")
				}
			}
		}
	}
	if len(issues) > 0 {
		sort.Strings(issues)
		return fmt.Errorf("refused by the sensitive data policy:\n  %s", strings.Join(issues, "\n  "))
	}
	return nil
}

// RepoFile is the one file the sync repository tracks. Everything else in the configuration
// folder is this Mac's expanded copy of it, which capture, restore and the Settings tab use.
const RepoFile = "heron.json"

// snapshot packs the configuration folder into a bundle after the policy check.
func (e *Engine) snapshot() (Bundle, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Bundle{}, err
	}
	files, err := e.folder()
	if err != nil {
		return Bundle{}, err
	}
	if err = e.screen(files); err != nil {
		return Bundle{}, err
	}
	b, skipped, err := toBundle(files, home)
	for _, s := range skipped {
		fmt.Fprintf(e.Out, "warning: %s: not a settings file heron knows, not synced\n", s)
	}
	return b, err
}

func encodeBundle(b Bundle) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(b)
	return buf.Bytes(), err
}

func decodeBundle(data []byte) (Bundle, error) {
	var b Bundle
	if len(data) > maxBundle {
		return b, fmt.Errorf("larger than 64 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return b, err
	}
	if dec.More() {
		return b, fmt.Errorf("unexpected data after the JSON object")
	}
	return b, nil
}

// expand turns heron.json data into folder files, validated and policy-checked.
func (e *Engine) expand(data []byte) (map[string][]byte, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	b, err := decodeBundle(data)
	if err != nil {
		return nil, fmt.Errorf("not a heron file: %w", err)
	}
	files, err := b.files(home)
	if err != nil {
		return nil, err
	}
	return files, e.screen(files)
}

// pack writes heron.json from the folder. It is the same file heron export writes,
// without the export time, so an unchanged folder gives an unchanged file.
func (e *Engine) pack() error {
	b, err := e.snapshot()
	if err != nil {
		return err
	}
	data, err := encodeBundle(b)
	if err != nil {
		return err
	}
	p := filepath.Join(e.Paths.Config, e.activeFile())
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return writeAtomic(p, data, 0644)
}

// Export writes the configuration folder to one JSON file ("-" for standard output).
func (e *Engine) Export(dest string) error {
	files, err := e.folder()
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("nothing to export in %s; run heron import and heron capture first", e.Paths.Config)
	}
	b, err := e.snapshot()
	if err != nil {
		return err
	}
	b.Exported = time.Now().UTC().Format(time.RFC3339)
	data, err := encodeBundle(b)
	if err != nil {
		return err
	}
	if dest == "-" {
		_, err = e.Out.Write(data)
		return err
	}
	if err = writeAtomic(dest, data, 0600); err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "Exported %d apps and settings for %d apps to %s\n", countApps(b.Apps), len(b.Settings), dest)
	fmt.Fprintln(e.Out, "On the other Mac: heron import", dest)
	return nil
}

func countApps(l []string) int {
	n := 0
	for _, s := range l {
		if s = strings.TrimSpace(s); s != "" && !strings.HasPrefix(s, "#") {
			n++
		}
	}
	return n
}

// changes lists what turning have into want adds, changes and removes, sorted.
func changes(have, want map[string][]byte) (added, changed, removed []string) {
	for rel, d := range want {
		if old, ok := have[rel]; !ok {
			added = append(added, rel)
		} else if !bytes.Equal(old, d) {
			changed = append(changed, rel)
		}
	}
	for rel := range have {
		if _, ok := want[rel]; !ok {
			removed = append(removed, rel)
		}
	}
	sort.Strings(added)
	sort.Strings(changed)
	sort.Strings(removed)
	return
}

// mirror makes the folder match want, backing up what it replaces or removes under
// backups/<kind>/<time>/ in the state folder.
func (e *Engine) mirror(want map[string][]byte, kind string) error {
	have, err := e.folder()
	if err != nil {
		return err
	}
	added, changed, removed := changes(have, want)
	backup := filepath.Join(e.Paths.State, "backups", kind, time.Now().UTC().Format("20060102T150405.000Z"))
	for _, rel := range append(append([]string{}, changed...), removed...) {
		if err = writeAtomic(filepath.Join(backup, filepath.FromSlash(rel)), have[rel], 0600); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
	}
	for _, rel := range append(append([]string{}, added...), changed...) {
		if err = writeAtomic(filepath.Join(e.Paths.Config, filepath.FromSlash(rel)), want[rel], 0644); err != nil {
			return err
		}
	}
	for _, rel := range removed {
		p := filepath.Join(e.Paths.Config, filepath.FromSlash(rel))
		if err = os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		pruneEmpty(filepath.Dir(p), e.Paths.Config)
	}
	if len(changed)+len(removed) > 0 {
		fmt.Fprintln(e.Out, "Previous files backed up to", backup)
	}
	return nil
}

// unpack expands the repository's heron.json into the folder.
func (e *Engine) unpack(kind string) error {
	file := e.activeFile()
	data, err := os.ReadFile(filepath.Join(e.Paths.Config, file))
	if os.IsNotExist(err) && file == RepoFile {
		return nil // a repository from before heron.json; its files are already in place
	}
	if err != nil {
		return err
	}
	want, err := e.expand(data)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return e.mirror(want, kind)
}

// Import replaces the configuration folder's contents with a heron file, after showing
// what changes and asking. Files it replaces or removes are backed up first. With Git
// sync set up, the result is committed and pushed like any other change.
func (e *Engine) Import(src string, yes bool) error {
	var r io.Reader = e.In
	if src != "-" {
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	} else if !yes {
		return fmt.Errorf("reading from standard input needs --yes")
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBundle+1))
	if err != nil {
		return err
	}
	b, err := decodeBundle(data)
	if err != nil {
		return fmt.Errorf("%s is not a heron file: %w", src, err)
	}
	want, err := e.expand(data)
	if err != nil {
		return err
	}
	have, err := e.folder()
	if err != nil {
		return err
	}
	added, changed, removed := changes(have, want)
	if len(added)+len(changed)+len(removed) == 0 {
		fmt.Fprintln(e.Out, "Already up to date.")
		return nil
	}
	e.preview(src, b, have, added, changed, removed)
	if !yes && !e.confirm(fmt.Sprintf("Apply to %s (profile %s)? y/N ", e.Paths.Config, e.Profile())) {
		fmt.Fprintln(e.Out, "Nothing changed.")
		return nil
	}
	if err = e.mirror(want, "import"); err != nil {
		return err
	}
	if err = e.AutoSync("import " + filepath.Base(src)); err != nil {
		return err
	}
	fmt.Fprintln(e.Out, "Imported. Next: heron land, then heron restore")
	return nil
}

func (e *Engine) preview(src string, b Bundle, have map[string][]byte, added, changed, removed []string) {
	fmt.Fprintf(e.Out, "Import %s", src)
	if b.Exported != "" {
		fmt.Fprintf(e.Out, " (exported %s)", b.Exported)
	}
	fmt.Fprintln(e.Out)
	// The app list decides what land installs, so show it line by line.
	oldApps, newApps := map[string]bool{}, map[string]bool{}
	for _, l := range lines(have["heron.txt"]) {
		oldApps[strings.TrimSpace(l)] = true
	}
	for _, l := range b.Apps {
		newApps[strings.TrimSpace(l)] = true
	}
	var appLines []string
	for _, l := range b.Apps {
		if s := strings.TrimSpace(l); s != "" && !strings.HasPrefix(s, "#") && !oldApps[s] {
			appLines = append(appLines, "+ "+s)
		}
	}
	for _, l := range lines(have["heron.txt"]) {
		if s := strings.TrimSpace(l); s != "" && !strings.HasPrefix(s, "#") && !newApps[s] {
			appLines = append(appLines, "- "+s)
		}
	}
	if len(appLines) > 0 {
		fmt.Fprintln(e.Out, "Apps")
		for _, l := range appLines {
			fmt.Fprintln(e.Out, "  "+l)
		}
	}
	var other []string
	for _, group := range []struct {
		mark  string
		paths []string
	}{{"+", added}, {"~", changed}, {"-", removed}} {
		for _, rel := range group.paths {
			if rel != "heron.txt" {
				other = append(other, group.mark+" "+rel)
			}
		}
	}
	if len(other) > 0 {
		fmt.Fprintln(e.Out, "Files")
		for _, l := range other {
			fmt.Fprintln(e.Out, "  "+l)
		}
	}
}

func pruneEmpty(dir, root string) {
	for dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)) {
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func writeAtomic(p string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".heron-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, p)
}

func (e *Engine) confirm(prompt string) bool {
	fmt.Fprint(e.Out, prompt)
	answer, _ := bufio.NewReader(e.In).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == "yes"
}
