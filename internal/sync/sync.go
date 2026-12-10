// Package sync manages the Git-backed configuration repository.
package sync

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/internal/settings"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"howett.net/plist"
)

type Engine struct {
	Paths  config.Paths
	Runner brew.Runner
	Out    io.Writer
	In     io.Reader
	Policy *policy.Policy
}
type state struct {
	LastApproved string `json:"last_approved"`
	LastNotified string `json:"last_notified,omitempty"`
}

func New(p config.Paths, r brew.Runner, out io.Writer, in io.Reader) (*Engine, error) {
	h, e := os.UserHomeDir()
	if e != nil {
		return nil, e
	}
	pol, e := policy.New(h)
	return &Engine{p, r, out, in, pol}, e
}
func (e *Engine) git(args ...string) (string, error) {
	b, err := e.Runner.Run("git", append([]string{"-C", e.Paths.Config}, args...)...)
	return strings.TrimSpace(string(b)), err
}
func (e *Engine) push(args ...string) error {
	a := append([]string{"-C", e.Paths.Config, "push"}, args...)
	if r, ok := e.Runner.(interface {
		RunContext(context.Context, string, ...string) ([]byte, error)
	}); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := r.RunContext(ctx, "git", a...)
		return err
	}
	_, err := e.Runner.Run("git", a...)
	return err
}
func (e *Engine) readState() state {
	b, _ := os.ReadFile(filepath.Join(e.Paths.State, "sync.json"))
	var s state
	_ = json.Unmarshal(b, &s)
	return s
}
func (e *Engine) approved() string { return e.readState().LastApproved }
func (e *Engine) writeState(s state) error {
	if err := os.MkdirAll(e.Paths.State, 0700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(filepath.Join(e.Paths.State, "sync.json"), append(b, '\n'), 0600)
}
func (e *Engine) save(sha string) error {
	s := e.readState()
	s.LastApproved = sha
	return e.writeState(s)
}
func (e *Engine) head() string { s, _ := e.git("rev-parse", "HEAD"); return s }
func (e *Engine) ready() bool {
	_, err := e.git("rev-parse", "--git-dir")
	if err != nil {
		return false
	}
	_, err = e.git("remote", "get-url", "origin")
	return err == nil
}

const gitignore = `# heron syncs only profiles/<name>.json. Everything else in this folder is this Mac's
# expanded copy of its active profile, rebuilt after every sync.
/*
!/profiles/
!/.gitignore
`

func (e *Engine) ignore() error {
	path := filepath.Join(e.Paths.Config, ".gitignore")
	if b, err := os.ReadFile(path); err == nil && string(b) == gitignore {
		return nil
	}
	return os.WriteFile(path, []byte(gitignore), 0644)
}
func (e *Engine) Init(clone, remote, create string) error {
	n := 0
	for _, s := range []string{clone, remote, create} {
		if s != "" {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("specify exactly one of --clone, --remote or --create")
	}
	if clone != "" {
		entries, err := os.ReadDir(e.Paths.Config)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("config directory is not empty")
		}
		if err = os.MkdirAll(filepath.Dir(e.Paths.Config), 0755); err != nil {
			return err
		}
		if _, err = e.Runner.Run("git", "clone", clone, e.Paths.Config); err != nil {
			return fmt.Errorf("clone %s: %w%s", clone, err, gitHint(err))
		}
		if err = e.ignore(); err != nil {
			return err
		}
		if err = e.unpack("sync"); err != nil {
			return err
		}
		return e.save(e.head())
	}
	if create != "" {
		if _, err := e.Runner.Run("gh", "auth", "status"); err != nil {
			return fmt.Errorf("gh authentication required: %w", err)
		}
	}
	if err := os.MkdirAll(e.Paths.Config, 0755); err != nil {
		return err
	}
	if _, err := e.git("rev-parse", "--git-dir"); err != nil {
		if _, err = e.git("init", "-b", "main"); err != nil {
			return err
		}
	}
	if err := e.ignore(); err != nil {
		return err
	}
	if remote != "" {
		if _, err := e.git("remote", "get-url", "origin"); err == nil {
			if _, err = e.git("remote", "set-url", "origin", remote); err != nil {
				return err
			}
		} else if _, err = e.git("remote", "add", "origin", remote); err != nil {
			return err
		}
	}
	if err := e.commit("init"); err != nil {
		return err
	}
	if create != "" {
		b, err := e.Runner.Run("gh", "repo", "create", create, "--private", "--source", e.Paths.Config, "--remote", "origin", "--push")
		if err != nil {
			return fmt.Errorf("create private repo: %w", err)
		}
		fmt.Fprintln(e.Out, strings.TrimSpace(string(b)))
		return e.save(e.head())
	}
	if err := e.push("-u", "origin", "main"); err != nil {
		return fmt.Errorf("initial push: %w%s", err, gitHint(err))
	}
	return e.save(e.head())
}
func (e *Engine) checkFile(path string, data []byte) []string {
	var issues []string
	check := func(key string, v any) {
		if blocked, rule := e.Policy.Check(key, v); blocked {
			if key == "" {
				issues = append(issues, fmt.Sprintf("%s: %s", path, rule))
			} else {
				issues = append(issues, fmt.Sprintf("%s: %s: %s", path, key, rule))
			}
		}
	}
	var walk func(string, any)
	walk = func(k string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if k != "" {
				check(k, v)
			}
			for key, val := range x {
				p := key
				if k != "" {
					p = k + "." + key
				}
				walk(p, val)
			}
		case []any:
			check(k, v)
			for _, val := range x {
				walk(k, val)
			}
		default:
			check(k, v)
		}
	}
	if len(data) > 1024*1024 {
		return []string{path + ": file exceeds 1 MiB"}
	}
	if !utf8.Valid(data) && !strings.HasSuffix(strings.ToLower(path), ".plist") {
		return []string{path + ": binary file is not permitted"}
	}
	var parsed any
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".plist") {
		if _, err := plist.Unmarshal(data, &parsed); err != nil {
			return []string{path + ": invalid plist"}
		}
		walk("", parsed)
	} else if strings.HasSuffix(lower, ".json") || strings.HasSuffix(lower, ".jsonc") {
		v, err := settings.ParseJSONC(data)
		if err != nil {
			return []string{path + ": invalid JSON"}
		}
		walk("", v)
	}
	if utf8.Valid(data) {
		check("", string(data))
		for i, line := range strings.Split(string(data), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				check(strings.TrimSpace(k), strings.TrimSpace(v))
			} else {
				_ = i
			}
		}
	}
	return issues
}
func (e *Engine) commit(reason string) error {
	if err := e.pack(); err != nil {
		return err
	}
	if err := e.ignore(); err != nil {
		return err
	}
	// Older repositories tracked the folder itself or the default profile at the root.
	tracked, err := e.git("ls-files", "-z")
	if err != nil {
		return err
	}
	var old []string
	for _, name := range strings.Split(tracked, "\x00") {
		if name == legacyProfileFile {
			// pack saved the active profile. Preserve the old default when another profile
			// is active and has therefore been packed instead.
			dest := filepath.Join(e.Paths.Config, defaultProfileFile)
			if _, err = os.Stat(dest); os.IsNotExist(err) {
				data, er := os.ReadFile(filepath.Join(e.Paths.Config, legacyProfileFile))
				if er != nil {
					return er
				}
				if err = writeAtomic(dest, data, 0644); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			if _, err = e.git("rm", "-q", "--", legacyProfileFile); err != nil {
				return err
			}
			reason = "move to " + defaultProfileFile
			fmt.Fprintf(e.Out, "Moving %s to %s\n", legacyProfileFile, defaultProfileFile)
			continue
		}
		if name != "" && !isProfileFile(name) && name != ".gitignore" {
			old = append(old, name)
		}
	}
	if len(old) > 0 {
		if _, err = e.git(append([]string{"rm", "-q", "--cached", "--"}, old...)...); err != nil {
			return err
		}
		reason = "move to " + defaultProfileFile
		fmt.Fprintf(e.Out, "Converting the repository to %s (%d old files stay here as this Mac's copy)\n", defaultProfileFile, len(old))
	}
	if _, err := e.git("add", "-A"); err != nil {
		return err
	}
	names, err := e.git("diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z")
	if err != nil {
		return err
	}
	var issues []string
	for _, name := range strings.Split(names, "\x00") {
		if name == "" {
			continue
		}
		mode, er := e.git("ls-files", "-s", "--", name)
		if er != nil {
			return er
		}
		if strings.HasPrefix(mode, "120000 ") {
			issues = append(issues, name+": symlink is not permitted")
			continue
		}
		data, er := e.Runner.Run("git", "-C", e.Paths.Config, "show", ":"+name)
		if er != nil {
			return er
		}
		if isProfileFile(name) {
			// Checked file by file, as the folder it expands to.
			if _, er = e.expand(data); er != nil {
				issues = append(issues, name+": "+er.Error())
			}
			continue
		}
		if strings.HasPrefix(name, "profiles/") {
			issues = append(issues, name+": not a profile file (profiles/<name>.json)")
			continue
		}
		issues = append(issues, e.checkFile(name, data)...)
	}
	if len(issues) > 0 {
		sort.Strings(issues)
		return fmt.Errorf("sync blocked by policy:\n%s", strings.Join(issues, "\n"))
	}
	changed, err := e.git("diff", "--cached", "--name-only")
	if err != nil {
		return err
	}
	if changed == "" {
		return nil
	}
	host, _ := os.Hostname()
	host = strings.Split(host, ".")[0]
	_, err = e.git("commit", "-m", fmt.Sprintf("heron: %s (%s)", reason, host))
	return err
}

// SaveLocal commits the configuration folder without pushing; heron sync pushes it later.
// Without a repository the folder alone holds the change.
func (e *Engine) SaveLocal(reason string) error {
	if !e.ready() {
		return nil
	}
	return e.commit(reason)
}

func (e *Engine) AutoSync(reason string) error {
	if !e.ready() {
		return nil
	}
	before := e.head()
	if err := e.commit(reason); err != nil {
		return err
	}
	if e.head() == before {
		if reason != "manual sync" {
			return nil
		}
		local, err := e.git("rev-list", "--count", "origin/main..HEAD")
		if err != nil {
			return err
		}
		if local == "0" {
			return nil
		}
	}
	if err := e.push(); err != nil {
		if reason == "manual sync" {
			return fmt.Errorf("push failed: %w%s", err, gitHint(err))
		}
		fmt.Fprintln(e.Out, "committed locally; will push on next sync")
		return nil
	}
	return e.save(e.head())
}
func (e *Engine) fetch() error {
	if !e.ready() {
		return fmt.Errorf("sync is not initialized")
	}
	if _, err := e.git("fetch", "origin"); err != nil {
		return fmt.Errorf("fetch origin: %w%s", err, gitHint(err))
	}
	return nil
}
func (e *Engine) base(remote string) string {
	a := e.approved()
	if a != "" {
		if _, err := e.git("merge-base", "--is-ancestor", a, remote); err == nil {
			return a
		}
	}
	b, _ := e.git("merge-base", "HEAD", remote)
	return b
}

// Check fetches incoming commits without changing the working tree or HEAD.
func (e *Engine) Check(notify bool) (int, error) {
	if !e.ready() {
		return 0, nil
	}
	in, err := e.Incoming()
	if err != nil {
		if strings.HasPrefix(err.Error(), "fetch origin:") {
			fmt.Fprintf(e.Out, "fetch origin failed: %v\n", strings.TrimPrefix(err.Error(), "fetch origin: "))
			return 0, nil
		}
		return 0, err
	}
	remote, incoming := in.Remote, in.Count
	if incoming == 0 {
		fmt.Fprintln(e.Out, "up to date")
		return 0, nil
	}
	fmt.Fprintf(e.Out, "%d incoming change(s); run heron sync review\n", incoming)
	s := e.readState()
	if notify && s.LastNotified != remote {
		script := fmt.Sprintf("display notification \"%d incoming change(s) — run heron sync review\" with title \"heron\"", incoming)
		if _, err := e.Runner.Run("osascript", "-e", script); err != nil {
			return incoming, fmt.Errorf("notification: %w", err)
		}
		s.LastNotified = remote
		if err := e.writeState(s); err != nil {
			return incoming, err
		}
	}
	return incoming, nil
}

// Status commits local changes (packing the active profile, converting an older repository),
// fetches, reports incoming commits and pushes when that needs no merge.
func (e *Engine) Status() error {
	if err := e.fetch(); err != nil {
		return err
	}
	if err := e.commit("sync"); err != nil {
		return err
	}
	info, err := e.Summary()
	if err != nil {
		return err
	}
	fmt.Fprintf(e.Out, "Local commits not pushed: %d\nIncoming commits: %d\n", info.Unpushed, info.Incoming)
	if info.Incoming != 0 {
		remote, err := e.git("rev-parse", "origin/main")
		if err != nil {
			return err
		}
		log, _ := e.git("log", "--oneline", e.base(remote)+".."+remote)
		fmt.Fprintln(e.Out, log)
	}
	fmt.Fprintf(e.Out, "Last approved: %s\n", info.LastApproved)
	if info.Unpushed != 0 {
		if _, err = e.git("merge-base", "--is-ancestor", "origin/main", "HEAD"); err == nil {
			if e.push() == nil {
				fmt.Fprintln(e.Out, "Pushed to origin.")
				return e.save(e.head())
			}
			fmt.Fprintln(e.Out, "committed locally; will push on next sync")
		} else {
			fmt.Fprintln(e.Out, "Not pushed yet: another Mac pushed first. Run heron sync review to bring its changes in; heron pushes after you accept.")
		}
	}
	return nil
}

func (e *Engine) show(rev, path string) []byte {
	b, err := e.Runner.Run("git", "-C", e.Paths.Config, "show", rev+":"+path)
	if err != nil {
		return nil
	}
	return b
}
func flatten(prefix string, v any, out map[string]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			flatten(p, v, out)
		}
	default:
		b, _ := json.Marshal(x)
		out[prefix] = string(b)
	}
}

// structured reports whether a snapshot file is JSON or plist data rather than free text or code.
func structured(path string, b []byte) bool {
	if len(b) == 0 {
		return true
	}
	if strings.HasSuffix(strings.ToLower(path), ".plist") {
		var v any
		_, err := plist.Unmarshal(b, &v)
		return err == nil
	}
	_, err := settings.ParseJSONC(b)
	return err == nil
}

// script reports files an app executes, so incoming edits are high risk.
func script(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".lua", ".sh", ".zsh", ".bash", ".fish", ".py", ".js", ".ts", ".rb", ".applescript", ".scpt":
		return true
	}
	return false
}

// lineChanges lists removed then added lines, so nothing in a text or code file is hidden from review.
func lineChanges(old, cur []byte) []string {
	count := map[string]int{}
	for _, l := range strings.Split(string(old), "\n") {
		count[l]++
	}
	var added []string
	for _, l := range strings.Split(string(cur), "\n") {
		if count[l] > 0 {
			count[l]--
			continue
		}
		added = append(added, "+ "+l)
	}
	var removed []string
	for _, l := range strings.Split(string(old), "\n") {
		if count[l] > 0 {
			count[l]--
			removed = append(removed, "- "+l)
		}
	}
	return append(removed, added...)
}

func short(s string) string {
	if len(s) > 60 {
		return s[:57] + "..."
	}
	return s
}

func settingValues(path string, b []byte) map[string]string {
	m := map[string]string{}
	if len(b) == 0 {
		return m
	}
	var v any
	var err error
	if strings.HasSuffix(strings.ToLower(path), ".plist") {
		_, err = plist.Unmarshal(b, &v)
	} else {
		v, err = settings.ParseJSONC(b)
	}
	if err == nil {
		flatten("", v, m)
	} else {
		for _, line := range strings.Split(string(b), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok {
				m[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	return m
}

type Groups struct{ High, Medium, Low []string }
type Incoming struct {
	Remote, Base                 string
	Count                        int
	Log                          []string
	Groups                       Groups
	AppsChanged, SettingsChanged bool
}
type StatusInfo struct {
	Initialized                bool
	Remote, Branch             string
	Unpushed, Incoming         int
	LastApproved, LastNotified string
}

// Summary reads local Git metadata without contacting the remote.
func (e *Engine) Summary() (StatusInfo, error) {
	var s StatusInfo
	s.Initialized = e.ready()
	if !s.Initialized {
		return s, nil
	}
	var err error
	if s.Remote, err = e.git("remote", "get-url", "origin"); err != nil {
		return s, err
	}
	if s.Branch, err = e.git("branch", "--show-current"); err != nil {
		return s, err
	}
	state := e.readState()
	s.LastApproved, s.LastNotified = state.LastApproved, state.LastNotified
	remote, err := e.git("rev-parse", "origin/main")
	if err != nil {
		return s, nil
	}
	base := e.base(remote)
	if base == "" {
		return s, fmt.Errorf("no common ancestor with origin/main")
	}
	local, err := e.git("rev-list", "--count", "origin/main..HEAD")
	if err != nil {
		return s, err
	}
	incoming, err := e.git("rev-list", "--count", base+".."+remote)
	if err != nil {
		return s, err
	}
	s.Unpushed, err = strconv.Atoi(local)
	if err != nil {
		return s, err
	}
	s.Incoming, err = strconv.Atoi(incoming)
	return s, err
}

// Incoming fetches and describes the exact remote revision to be reviewed.
func (e *Engine) Incoming() (Incoming, error) {
	if err := e.fetch(); err != nil {
		return Incoming{}, err
	}
	remote, err := e.git("rev-parse", "origin/main")
	if err != nil {
		return Incoming{}, err
	}
	base := e.base(remote)
	if base == "" {
		return Incoming{}, fmt.Errorf("no common ancestor with origin/main")
	}
	countText, err := e.git("rev-list", "--count", base+".."+remote)
	if err != nil {
		return Incoming{}, err
	}
	count, err := strconv.Atoi(countText)
	if err != nil {
		return Incoming{}, err
	}
	in := Incoming{Remote: remote, Base: base, Count: count}
	if count == 0 {
		return in, nil
	}
	log, err := e.git("log", "--oneline", base+".."+remote)
	if err != nil {
		return Incoming{}, err
	}
	if log != "" {
		in.Log = strings.Split(log, "\n")
	}
	// Compare the expanded files, so review shows settings file by file, not one JSON diff.
	baseFiles, err := e.filesAt(base)
	if err != nil {
		return Incoming{}, err
	}
	remoteFiles, err := e.filesAt(remote)
	if err != nil {
		return Incoming{}, err
	}
	added, changed, removed := changes(baseFiles, remoteFiles)
	names := append(append(added, changed...), removed...)
	sort.Strings(names)
	var high, medium, low []string
	apps, preferences := false, false
	for _, path := range names {
		old, newData := baseFiles[path], remoteFiles[path]
		if path == "heron.txt" || path == "baton.txt" || path == "apps.txt" || strings.HasPrefix(path, "machines/") { // baton.txt, apps.txt: earlier names
			apps = true
			oldLines := map[string]bool{}
			for _, l := range strings.Split(string(old), "\n") {
				oldLines[strings.TrimSpace(l)] = true
			}
			newLines := map[string]bool{}
			for _, l := range strings.Split(string(newData), "\n") {
				l = strings.TrimSpace(l)
				newLines[l] = true
				if l == "" || oldLines[l] {
					continue
				}
				f := strings.Fields(l)
				if len(f) > 1 && (f[0] == "tap" || f[0] == "brew" || f[0] == "cask" || f[0] == "mas") {
					label := path + ": + " + l
					if f[0] == "tap" && !strings.HasPrefix(f[1], "homebrew/") {
						label += " [third-party tap]"
					}
					high = append(high, label)
				} else {
					low = append(low, path+": + "+l)
				}
			}
			for _, l := range strings.Split(string(old), "\n") {
				l = strings.TrimSpace(l)
				if l != "" && !newLines[l] {
					low = append(low, path+": - "+l)
				}
			}
			continue
		}
		if strings.HasPrefix(path, "settings/") && !strings.HasSuffix(path, "/exclude.txt") {
			preferences = true
			if !structured(path, old) || !structured(path, newData) {
				group := &medium
				tag := ""
				if script(path) {
					group, tag = &high, " [script: runs when the app starts]"
				}
				if len(e.checkFile(path, newData)) > 0 {
					*group = append(*group, path+tag+": WARNING: policy-blocked content; lines not shown")
					continue
				}
				*group = append(*group, path+tag+":")
				for _, l := range lineChanges(old, newData) {
					*group = append(*group, "    "+l)
				}
				continue
			}
			oldMap, newMap := settingValues(path, old), settingValues(path, newData)
			keys := map[string]bool{}
			for k := range oldMap {
				keys[k] = true
			}
			for k := range newMap {
				keys[k] = true
			}
			var ks []string
			for k := range keys {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			if len(ks) == 0 {
				medium = append(medium, path+": changed")
			}
			for _, k := range ks {
				a, aok := oldMap[k]
				b, bok := newMap[k]
				if a == b && aok == bok {
					continue
				}
				kind := "~"
				if !aok {
					kind = "+"
				}
				if !bok {
					kind = "-"
				}
				if blocked, _ := e.Policy.Check(k, a); blocked {
					a = "[masked]"
				}
				if blocked, _ := e.Policy.Check(k, b); blocked {
					b = "[masked]"
				}
				label := fmt.Sprintf("%s: + %s = %s", path, k, short(b))
				switch kind {
				case "-":
					label = fmt.Sprintf("%s: - %s = %s", path, k, short(a))
				case "~":
					label = fmt.Sprintf("%s: ~ %s: %s → %s", path, k, short(a), short(b))
				}
				if a == "[masked]" || b == "[masked]" {
					label += " [WARNING: policy-blocked value in repo]"
				}
				medium = append(medium, label)
			}
			if len(e.checkFile(path, newData)) > 0 {
				medium = append(medium, path+": WARNING: policy-blocked content masked")
			}
			continue
		}
		low = append(low, path+": changed")
	}
	// Other profiles are listed, not detailed: they change nothing on this Mac.
	active := e.activeFile()
	others := map[string]bool{}
	for _, rev := range []string{base, remote} {
		for _, f := range e.profileFilesAt(rev) {
			if f != active {
				others[f] = true
			}
		}
	}
	var otherNames []string
	for f := range others {
		otherNames = append(otherNames, f)
	}
	sort.Strings(otherNames)
	for _, f := range otherNames {
		old, cur := e.profileDataAt(base, f), e.profileDataAt(remote, f)
		switch {
		case old == nil:
			low = append(low, "profile "+profileName(f)+": added")
		case cur == nil:
			low = append(low, "profile "+profileName(f)+": removed")
		case !bytes.Equal(old, cur):
			low = append(low, "profile "+profileName(f)+": changed (not the profile this Mac uses)")
		}
	}
	in.Groups = Groups{High: high, Medium: medium, Low: low}
	in.AppsChanged, in.SettingsChanged = apps, preferences
	return in, nil
}

func (e *Engine) Review(yes bool) error {
	in, err := e.Incoming()
	if err != nil {
		return err
	}
	if in.Count == 0 {
		fmt.Fprintln(e.Out, "up to date")
		return nil
	}
	for _, g := range []struct {
		name  string
		lines []string
	}{{"HIGH", in.Groups.High}, {"MEDIUM", in.Groups.Medium}, {"LOW", in.Groups.Low}} {
		if len(g.lines) > 0 {
			fmt.Fprintln(e.Out, g.name)
			for _, l := range g.lines {
				fmt.Fprintln(e.Out, "  "+l)
			}
		}
	}
	if len(in.Groups.High)+len(in.Groups.Medium)+len(in.Groups.Low) == 0 {
		fmt.Fprintf(e.Out, "%d incoming commit(s) change nothing on this Mac: it already has the same apps and settings.\nAccepting joins the two histories so heron can push your own changes.\n", in.Count)
	}
	if !yes {
		fmt.Fprint(e.Out, "Accept these changes? y/N ")
		answer, _ := bufio.NewReader(e.In).ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer != "y" && answer != "yes" {
			return nil
		}
	}
	if err := e.Accept(in); err != nil {
		return err
	}
	if in.AppsChanged {
		fmt.Fprintln(e.Out, "Next: heron land")
	}
	if in.SettingsChanged {
		fmt.Fprintln(e.Out, "Next: heron restore")
	}
	return nil
}

// Accept applies only the revision that was reviewed.
func (e *Engine) Accept(in Incoming) error {
	if in.Remote == "" || in.Count <= 0 {
		return fmt.Errorf("no incoming changes to accept")
	}
	if err := e.fetch(); err != nil {
		return err
	}
	remote, err := e.git("rev-parse", "origin/main")
	if err != nil {
		return err
	}
	if remote != in.Remote {
		return fmt.Errorf("origin/main changed; fetch and review again")
	}
	if err = e.AutoSync("before sync review"); err != nil {
		return err
	}
	local, err := e.git("rev-list", "--count", "origin/main..HEAD")
	if err != nil {
		return err
	}
	if local == "0" {
		if _, err = e.git("merge", "--ff-only", "origin/main"); err != nil {
			return fmt.Errorf("fast-forward failed: %w", err)
		}
	} else if err = e.mergeIncoming(remote); err != nil {
		return err
	}
	if err = e.unpack("sync"); err != nil {
		return err
	}
	if err = e.save(remote); err != nil {
		return err
	}
	if local != "0" {
		if err = e.push(); err != nil {
			fmt.Fprintln(e.Out, "committed locally; will push on next sync")
		} else {
			fmt.Fprintln(e.Out, "Pushed to origin.")
		}
	}
	return nil
}

// profileFilesAt lists canonical profile paths, including the default's old path.
func (e *Engine) profileFilesAt(rev string) []string {
	names, err := e.git("ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, n := range strings.Split(names, "\x00") {
		if n == legacyProfileFile {
			n = defaultProfileFile
		}
		if isProfileFile(n) && !seen[n] {
			out = append(out, n)
			seen[n] = true
		}
	}
	sort.Strings(out)
	return out
}

// mergeIncoming merges the reviewed revision into local commits profile by profile and
// file by file (see merge3), and records the result as a merge commit.
func (e *Engine) mergeIncoming(remote string) error {
	base, err := e.git("merge-base", "HEAD", remote)
	if err != nil {
		return fmt.Errorf("no common ancestor with origin/main")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	seen := map[string]bool{defaultProfileFile: true}
	files := []string{defaultProfileFile}
	for _, rev := range []string{base, "HEAD", remote} {
		for _, f := range e.profileFilesAt(rev) {
			if !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
	}
	sort.Strings(files[1:])
	writes := map[string][]byte{}
	var removes, conflicts []string
	for _, file := range files {
		b, l, r := e.profileDataAt(base, file), e.profileDataAt("HEAD", file), e.profileDataAt(remote, file)
		if b != nil && (l == nil && bytes.Equal(r, b) || r == nil && bytes.Equal(l, b)) && file != defaultProfileFile {
			removes = append(removes, file) // profile deleted on one Mac, unchanged on the other
			continue
		}
		if l == nil && r == nil && file != defaultProfileFile {
			continue
		}
		baseFiles, err := e.profileAt(base, file)
		if err != nil {
			return err
		}
		localFiles, err := e.profileAt("HEAD", file)
		if err != nil {
			return err
		}
		remoteFiles, err := e.profileAt(remote, file)
		if err != nil {
			return err
		}
		merged, c := merge3(baseFiles, localFiles, remoteFiles)
		for _, x := range c {
			if file != defaultProfileFile {
				x = "profile " + profileName(file) + ": " + x
			}
			conflicts = append(conflicts, x)
		}
		if len(c) > 0 {
			continue
		}
		if err = e.screen(merged); err != nil {
			return err
		}
		bundle, _, err := toBundle(merged, home)
		if err != nil {
			return err
		}
		if writes[file], err = encodeBundle(bundle); err != nil {
			return err
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("conflict: both Macs changed %s\nCapture or restore on one Mac so they match, then run heron sync review again", strings.Join(conflicts, ", "))
	}
	// Record both histories; the tree is set to the merged profile files below.
	if _, err = e.git("merge", "-s", "ours", "--no-commit", "--no-ff", remote); err != nil {
		_, _ = e.git("merge", "--abort")
		return fmt.Errorf("merge: %w", err)
	}
	for _, file := range files {
		data, ok := writes[file]
		if !ok {
			continue
		}
		if err = writeAtomic(filepath.Join(e.Paths.Config, filepath.FromSlash(file)), data, 0644); err != nil {
			break
		}
		if _, err = e.git("add", "--", file); err != nil {
			break
		}
	}
	for _, file := range removes {
		if err != nil {
			break
		}
		_, err = e.git("rm", "-q", "--ignore-unmatch", "--", file)
	}
	if err == nil {
		host, _ := os.Hostname()
		_, err = e.git("commit", "-q", "-m", fmt.Sprintf("heron: merge (%s)", strings.Split(host, ".")[0]))
	}
	if err != nil {
		_, _ = e.git("merge", "--abort")
		_, _ = e.git("checkout", "HEAD", "--", ".")
		return fmt.Errorf("merge: %w", err)
	}
	return nil
}

// gitHint explains common Git failures and what to do about them.
func gitHint(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "permission denied (publickey)"):
		return "\nGit couldn't sign in to GitHub over SSH. Use the HTTPS address instead (https://github.com/<owner>/<repo>.git) and heron will sign you in with the GitHub CLI, or add this Mac's SSH key to GitHub."
	case strings.Contains(msg, "host key verification failed"):
		return "\nThis Mac hasn't seen GitHub's SSH host key yet. Run ssh -T git@github.com once and accept it, or use the HTTPS address."
	case strings.Contains(msg, "repository not found"), strings.Contains(msg, "does not appear to be a git repository"):
		return "\nCheck the address. GitHub also says this about a private repository when Git isn't signed in: run gh auth login and gh auth setup-git (or answer y when heron asks), then try again."
	case strings.Contains(msg, "could not read username"), strings.Contains(msg, "authentication failed"), strings.Contains(msg, "terminal prompts disabled"), strings.Contains(msg, "invalid username or password"):
		return "\nGit couldn't sign in to GitHub. Run gh auth login, then gh auth setup-git, and try again."
	case strings.Contains(msg, "could not resolve host"), strings.Contains(msg, "unable to access"):
		return "\nCheck this Mac's internet connection and try again."
	}
	return ""
}
