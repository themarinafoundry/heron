package sync

import (
	"errors"
	"fmt"
	"sort"

	"github.com/themarinafoundry/heron/internal/ui"
)

// ErrNotSetUp means this Mac isn't connected to a repository yet.
var ErrNotSetUp = errors.New("this Mac isn't connected to GitHub yet")

// remoteHead fetches GitHub and returns its main branch, or "" for an empty repository.
func (e *Engine) remoteHead() (string, error) {
	if err := e.fetch(); err != nil {
		return "", err
	}
	sha, err := e.git("rev-parse", "--verify", "-q", "origin/main")
	if err != nil {
		return "", nil
	}
	return sha, nil
}

// Push sends this Mac's profile files to GitHub. It lists what changes there and asks
// first, unless yes is set. When GitHub has changes from another Mac it asks to keep them,
// with this Mac's version winning where both changed the same file; it never force-pushes.
func (e *Engine) Push(yes bool) error {
	if !e.ready() {
		return ErrNotSetUp
	}
	if err := e.commit("save"); err != nil {
		return err
	}
	remote, err := e.remoteHead()
	if err != nil {
		return err
	}
	head, prev := e.head(), e.head()
	switch {
	case remote == head:
		fmt.Fprintln(e.Out, "Nothing to push. GitHub already has this Mac's profiles.")
		return e.save(head)
	case remote != "" && e.ancestor(head, remote):
		fmt.Fprintln(e.Out, "Nothing to push. GitHub has newer changes from another Mac; get them with heron pull.")
		return nil
	case remote != "" && !e.ancestor(remote, head):
		base, err := e.git("merge-base", "HEAD", remote)
		if err != nil {
			return fmt.Errorf("this Mac and GitHub have no history in common")
		}
		incoming, err := e.Changes(base, remote)
		if err != nil {
			return err
		}
		fmt.Fprintln(e.Out, "GitHub has changes from another Mac that this Mac doesn't have:")
		PrintChanges(e.Out, incoming)
		fmt.Fprintln(e.Out, "heron keeps them. Where both Macs changed the same file, this Mac's version wins.")
		if !yes && !e.confirm("Continue? y/N ") {
			fmt.Fprintln(e.Out, "Nothing pushed.")
			return nil
		}
		if err = e.mergeIncoming(remote, "local"); err != nil {
			return err
		}
	}
	outgoing, err := e.Changes(remote, "HEAD")
	if err != nil {
		return err
	}
	if len(outgoing) == 0 {
		if err = e.push("origin", "HEAD:main"); err != nil {
			return fmt.Errorf("push: %w%s", err, gitHint(err))
		}
		fmt.Fprintln(e.Out, "GitHub is up to date.")
		return e.save(e.head())
	}
	fmt.Fprintln(e.Out, "Pushing overwrites these profiles on GitHub:")
	PrintChanges(e.Out, outgoing)
	if !yes && !e.confirm("Push and overwrite them on GitHub? y/N ") {
		if e.head() != prev {
			_, _ = e.git("reset", "-q", "--hard", prev)
		}
		fmt.Fprintln(e.Out, "Nothing pushed.")
		return nil
	}
	if err = e.push("origin", "HEAD:main"); err != nil {
		return fmt.Errorf("push: %w%s", err, gitHint(err))
	}
	fmt.Fprintln(e.Out, ui.OK("✓ Pushed "+plural(len(outgoing), "profile", "profiles")+" to GitHub."))
	return e.save(e.head())
}

// Pull brings GitHub's profile changes to this Mac's profile files after listing them and
// asking, unless yes is set. It installs nothing and touches no settings; heron land does.
// Where both changed the same file it asks which version to keep.
func (e *Engine) Pull(yes bool) error {
	if !e.ready() {
		return ErrNotSetUp
	}
	if err := e.commit("save"); err != nil {
		return err
	}
	remote, err := e.remoteHead()
	if err != nil {
		return err
	}
	head := e.head()
	if remote == "" {
		fmt.Fprintln(e.Out, "GitHub has no profiles yet. Send this Mac's with heron push.")
		return nil
	}
	if e.ancestor(remote, head) {
		fmt.Fprintln(e.Out, "Already up to date.")
		if remote != head {
			fmt.Fprintln(e.Out, "This Mac has changes GitHub doesn't; send them with heron push.")
		}
		return nil
	}
	ff := e.ancestor(head, remote)
	from := head
	if !ff {
		if from, err = e.git("merge-base", "HEAD", remote); err != nil {
			return fmt.Errorf("this Mac and GitHub have no history in common")
		}
	}
	incoming, err := e.Changes(from, remote)
	if err != nil {
		return err
	}
	if len(incoming) > 0 {
		fmt.Fprintln(e.Out, "Changes on GitHub:")
		PrintChanges(e.Out, incoming)
		if !yes && !e.confirm("Update this Mac's profile files with them? y/N ") {
			fmt.Fprintln(e.Out, "Nothing changed.")
			return nil
		}
	}
	if ff {
		if _, err = e.git("merge", "-q", "--ff-only", remote); err != nil {
			return fmt.Errorf("update: %w", err)
		}
	} else {
		err = e.mergeIncoming(remote, "")
		var conflict *ConflictError
		if errors.As(err, &conflict) {
			fmt.Fprintln(e.Out, "Both this Mac and GitHub changed:")
			for _, f := range conflict.Files {
				fmt.Fprintln(e.Out, "  "+ui.Warn(f))
			}
			prefer := "local"
			if !yes && e.confirm("Use GitHub's version of these? y = GitHub's, N = keep this Mac's ") {
				prefer = "remote"
			}
			err = e.mergeIncoming(remote, prefer)
		}
		if err != nil {
			return err
		}
	}
	if err = e.save(e.head()); err != nil {
		return err
	}
	var names []string
	for _, c := range incoming {
		names = append(names, c.Profile)
	}
	sort.Strings(names)
	if len(names) == 0 {
		fmt.Fprintln(e.Out, ui.OK("✓ Up to date with GitHub."))
		return nil
	}
	fmt.Fprintln(e.Out, ui.OK("✓ Updated "+plural(len(names), "profile", "profiles")+": "+joinNames(names)+"."))
	fmt.Fprintln(e.Out, "Apps and settings on this Mac are unchanged. Apply a profile with: heron land "+names[0])
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
