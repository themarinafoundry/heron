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
	reader *bufio.Reader // answers to confirm, buffered once so several questions can share In
}
type state struct {
	LastApproved string `json:"last_approved"`
}

func New(p config.Paths, r brew.Runner, out io.Writer, in io.Reader) (*Engine, error) {
	h, e := os.UserHomeDir()
	if e != nil {
		return nil, e
	}
	pol, e := policy.New(h)
	if e != nil {
		return nil, e
	}
	eng := &Engine{Paths: p, Runner: r, Out: out, In: in, Policy: pol}
	return eng, eng.migrateFolder()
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

// Ready reports whether this Mac is connected to a repository.
func (e *Engine) Ready() bool { return e.ready() }

func (e *Engine) ancestor(a, b string) bool {
	_, err := e.git("merge-base", "--is-ancestor", a, b)
	return err == nil
}

func (e *Engine) ready() bool {
	_, err := e.git("rev-parse", "--git-dir")
	if err != nil {
		return false
	}
	_, err = e.git("remote", "get-url", "origin")
	return err == nil
}

const gitignore = `# heron syncs only profiles/<name>.json.
/*
!/profiles/
!/.gitignore
`

// rules are a .gitignore's patterns without comments and blank lines.
func rules(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// ignore writes the .gitignore, unless one with the same patterns is there already.
func (e *Engine) ignore() error {
	path := filepath.Join(e.Paths.Config, ".gitignore")
	if b, err := os.ReadFile(path); err == nil && rules(string(b)) == rules(gitignore) {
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
		return e.cloneInto(clone)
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
		fmt.Fprintf(e.Out, "Converting the repository to %s\n", defaultProfileFile)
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

// SaveLocal commits the profile files without pushing; heron push sends them later.
// Without a repository the files alone hold the change.
func (e *Engine) SaveLocal(reason string) error {
	if !e.ready() {
		return nil
	}
	return e.commit(reason)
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

// ConflictError lists files both this Mac and GitHub changed differently.
type ConflictError struct{ Files []string }

func (c *ConflictError) Error() string {
	return "both this Mac and GitHub changed " + strings.Join(c.Files, ", ")
}

// mergeIncoming merges remote into local commits profile by profile and file by file (see
// merge3), and records the result as a merge commit. A file both sides changed is a
// *ConflictError, unless prefer is "local" or "remote", which picks that side's version.
func (e *Engine) mergeIncoming(remote, prefer string) error {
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
		if prefer != "" {
			pick := localFiles
			if prefer == "remote" {
				pick = remoteFiles
			}
			for _, x := range c {
				if d, ok := pick[x]; ok {
					merged[x] = d
				}
			}
			c = nil
		}
		for _, x := range c {
			conflicts = append(conflicts, profileName(file)+": "+location(x))
		}
		if len(c) > 0 {
			continue
		}
		if len(merged) == 0 && file != defaultProfileFile && l == nil && r == nil {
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
		return &ConflictError{Files: conflicts}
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
