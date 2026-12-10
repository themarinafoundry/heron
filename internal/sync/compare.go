package sync

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FileDiff compares expanded files. '+' belongs only to this Mac; '-' only to GitHub.
// Profile is empty for the profile this Mac uses.
type FileDiff struct {
	Profile string
	Path    string
	Lines   []string
}

type Comparison struct {
	Initialized        bool
	Unpushed, Incoming int
	Hosts              []string
	Files              []FileDiff
}

// Ready reports whether the configuration folder has a Git repository and origin.
func (e *Engine) Ready() bool { return e.ready() }

// Compare fetches GitHub and compares it to what committing the working folder would
// send, without writing, staging, or committing the snapshot.
func (e *Engine) Compare() (Comparison, error) {
	c := Comparison{Initialized: e.ready()}
	if !c.Initialized {
		return c, nil
	}
	if err := e.fetch(); err != nil {
		return c, err
	}
	var err error
	if c.Unpushed, err = e.commitCount("origin/main..HEAD"); err != nil {
		return c, err
	}
	if c.Incoming, err = e.commitCount("HEAD..origin/main"); err != nil {
		return c, err
	}
	log, err := e.git("log", "--format=%s%x09%an", "HEAD..origin/main")
	if err != nil {
		return c, err
	}
	hosts := map[string]bool{}
	for _, line := range strings.Split(log, "\n") {
		subject, author, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		host := author
		if start := strings.LastIndex(subject, " ("); start >= 0 && strings.HasSuffix(subject, ")") {
			host = subject[start+2 : len(subject)-1]
		}
		hosts[host] = true
	}
	for host := range hosts {
		c.Hosts = append(c.Hosts, host)
	}
	sort.Strings(c.Hosts)
	b, err := e.snapshot()
	if err != nil {
		return c, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return c, err
	}
	working, err := b.files(home)
	if err != nil {
		return c, err
	}
	active := e.activeFile()
	profiles := map[string]bool{active: true, RepoFile: true}
	for _, rev := range []string{"HEAD", "origin/main"} {
		for _, file := range e.profileFilesAt(rev) {
			profiles[file] = true
		}
	}
	matches, err := filepath.Glob(filepath.Join(e.Paths.Config, "profiles", "*.json"))
	if err != nil {
		return c, err
	}
	for _, file := range matches {
		rel := "profiles/" + filepath.Base(file)
		if isProfileFile(rel) {
			profiles[rel] = true
		}
	}
	files := []string{active}
	for file := range profiles {
		if file != active {
			files = append(files, file)
		}
	}
	sort.Strings(files[1:])
	for _, file := range files {
		local := working
		if file != active {
			local = map[string][]byte{}
			data, readErr := os.ReadFile(filepath.Join(e.Paths.Config, filepath.FromSlash(file)))
			if readErr == nil {
				local, err = e.expand(data)
			} else if !errors.Is(readErr, os.ErrNotExist) {
				err = readErr
			}
			if err != nil {
				return c, fmt.Errorf("%s: %w", file, err)
			}
		}
		remote, err := e.profileAt("origin/main", file)
		if err != nil {
			return c, err
		}
		added, changed, removed := changes(remote, local)
		paths := append(append(added, changed...), removed...)
		sort.Strings(paths)
		for _, path := range paths {
			diff := FileDiff{Path: path, Lines: lineChanges(remote[path], local[path])}
			if file != active {
				diff.Profile = profileName(file)
			}
			// Empty-file additions and newline-only changes still need a visible entry.
			if len(diff.Lines) == 0 && !bytes.Equal(remote[path], local[path]) {
				if strings.Join(lines(remote[path]), "\n") == strings.Join(lines(local[path]), "\n") {
					diff.Lines = []string{"(line endings changed)"}
				} else {
					// A reordered file has the same line multiset. Show both orders.
					for _, line := range lines(remote[path]) {
						diff.Lines = append(diff.Lines, "- "+line)
					}
					for _, line := range lines(local[path]) {
						diff.Lines = append(diff.Lines, "+ "+line)
					}
				}
			}
			if len(diff.Lines) == 0 {
				if _, ok := local[path]; ok {
					diff.Lines = []string{"+ (empty file)"}
				} else {
					diff.Lines = []string{"- (empty file)"}
				}
			}
			c.Files = append(c.Files, diff)
		}
	}
	return c, nil
}

func (e *Engine) commitCount(revs string) (int, error) {
	s, err := e.git("rev-list", "--count", revs)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(s)
}

// Push checks the latest remote before committing or pushing this Mac's changes.
func (e *Engine) Push() error {
	if err := e.fetch(); err != nil {
		return err
	}
	count, err := e.commitCount("HEAD..origin/main")
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("GitHub has changes from another Mac; Pull first")
	}
	if err = e.commit("sync"); err != nil {
		return err
	}
	if err = e.push("origin", "HEAD:main"); err != nil {
		return fmt.Errorf("push failed: %w%s", err, gitHint(err))
	}
	return e.save(e.head())
}

// Pull accepts the fetched revision using the existing fast-forward/file merge path.
func (e *Engine) Pull() (Incoming, error) {
	in, err := e.Incoming()
	if err != nil || in.Count == 0 {
		return in, err
	}
	// LastApproved can precede our own merge commit, which Accept also pushes.
	// Only commits absent from HEAD are incoming to this Mac.
	count, err := e.commitCount("HEAD.." + in.Remote)
	if err != nil {
		return in, err
	}
	if count == 0 {
		return Incoming{Remote: in.Remote, Base: in.Remote}, nil
	}
	in.Count = count
	return in, e.Accept(in)
}
