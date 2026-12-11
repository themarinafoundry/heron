package sync

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// legacyFolder is what heron 0.2 kept in the configuration folder next to profiles/: an
// expanded working copy of the profile this Mac used.
var legacyFolder = []string{"heron.txt", "app-settings.toml", "machines", "settings"}

// migrateFolder moves that working copy into its profile file once, then out of the way,
// so the profile files are the only copy of every profile.
func (e *Engine) migrateFolder() error {
	files, err := folderAt(e.Paths.Config)
	if err != nil || len(files) == 0 {
		return err
	}
	name := e.Landed()
	b, err := e.bundleAt(e.Paths.Config)
	if err != nil {
		return fmt.Errorf("moving this Mac's heron folder into profile %s: %w", name, err)
	}
	if _, ok := files["heron.txt"]; !ok {
		// Settings without an app list: keep the profile's own list.
		if old, err := e.readProfile(name); err == nil {
			b.Apps = old.Apps
		}
	}
	changed := true
	if old, err := e.readProfileData(profilePath(name)); err == nil {
		b.Exported = ""
		fresh, _ := encodeBundle(b)
		changed = !bytes.Equal(old, fresh)
	}
	if changed {
		if err = e.writeProfile(name, b); err != nil {
			return fmt.Errorf("moving this Mac's heron folder into profile %s: %w", name, err)
		}
	}
	backup := filepath.Join(e.Paths.State, "backups", "folder-"+time.Now().Format("20060102-150405"))
	if err = os.MkdirAll(backup, 0700); err != nil {
		return err
	}
	var moved []string
	for _, n := range legacyFolder {
		src := filepath.Join(e.Paths.Config, n)
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		if err := os.Rename(src, filepath.Join(backup, n)); err != nil {
			return fmt.Errorf("move %s to %s: %w", src, backup, err)
		}
		moved = append(moved, n)
	}
	sort.Strings(moved)
	out := e.Out
	if out == nil {
		out = io.Discard
	}
	fmt.Fprintf(out, "heron now keeps each profile in one file. This Mac's working copy of profile %s is saved in %s; the old folder is in %s\n", name, profilePath(name), backup)
	return nil
}

// cloneInto connects this Mac to an existing repository. Profiles made on this Mac before
// it was connected are added to the clone; any other files are moved to a backup.
func (e *Engine) cloneInto(url string) error {
	parent := filepath.Dir(e.Paths.Config)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".heron-clone-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dest := filepath.Join(tmp, "repo")
	if _, err = e.Runner.Run("git", "clone", url, dest); err != nil {
		return fmt.Errorf("clone %s: %w%s", url, err, gitHint(err))
	}
	local, _ := filepath.Glob(filepath.Join(e.Paths.Config, "profiles", "*.json"))
	sort.Strings(local)
	var added, differ []string
	for _, f := range local {
		rel := "profiles/" + filepath.Base(f)
		if !isProfileFile(rel) {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		theirs, err := os.ReadFile(filepath.Join(dest, rel))
		if os.IsNotExist(err) && rel == defaultProfileFile {
			theirs, err = os.ReadFile(filepath.Join(dest, legacyProfileFile))
		}
		switch {
		case err == nil:
			if !bytes.Equal(theirs, data) {
				differ = append(differ, profileName(rel))
			}
		case os.IsNotExist(err):
			if err = writeAtomic(filepath.Join(dest, rel), data, 0644); err != nil {
				return err
			}
			added = append(added, profileName(rel))
		default:
			return err
		}
	}
	backup := ""
	if entries, err := os.ReadDir(e.Paths.Config); err == nil && len(entries) > 0 {
		backup = filepath.Join(e.Paths.State, "backups", "config-"+time.Now().Format("20060102-150405"))
		if err = os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
			return err
		}
		if err = os.Rename(e.Paths.Config, backup); err != nil {
			return err
		}
	} else if err == nil {
		_ = os.Remove(e.Paths.Config)
	}
	if err = os.Rename(dest, e.Paths.Config); err != nil {
		return err
	}
	if err = e.ignore(); err != nil {
		return err
	}
	if err = e.save(e.head()); err != nil {
		return err
	}
	if len(differ) > 0 {
		fmt.Fprintf(e.Out, "Kept GitHub's copy of %s. This Mac's copy is in %s\n", joinNames(differ), backup)
	}
	if len(added) > 0 {
		fmt.Fprintf(e.Out, "Added this Mac's profiles to the repository: %s. heron push sends them to GitHub.\n", joinNames(added))
		return e.commit("add profiles")
	}
	return nil
}

func joinNames(names []string) string { return strings.Join(names, ", ") }
