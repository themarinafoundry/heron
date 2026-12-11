package sync

import (
	"bytes"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/ui"
)

// ProfileChange is what changed in one profile between two revisions.
type ProfileChange struct {
	Profile string
	Status  string   // "new", "deleted" or "changed"
	Lines   []string // "+ cask zed", "- brew go", "~ zsh settings"; details are indented
}

// maxDetail is how many changed lines or values heron lists for one file.
const maxDetail = 12

// Changes lists, profile by profile, what changes going from revision from to revision to.
// An empty from is an empty repository.
func (e *Engine) Changes(from, to string) ([]ProfileChange, error) {
	seen := map[string]bool{}
	var files []string
	for _, rev := range []string{from, to} {
		if rev == "" {
			continue
		}
		for _, f := range e.profileFilesAt(rev) {
			if !seen[f] {
				seen[f] = true
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	var out []ProfileChange
	for _, f := range files {
		had := from != "" && e.profileDataAt(from, f) != nil
		has := e.profileDataAt(to, f) != nil
		old, cur := map[string][]byte{}, map[string][]byte{}
		var err error
		if had {
			if old, err = e.profileAt(from, f); err != nil {
				return nil, err
			}
		}
		if has {
			if cur, err = e.profileAt(to, f); err != nil {
				return nil, err
			}
		}
		c := ProfileChange{Profile: profileName(f), Status: "changed"}
		switch {
		case !had && has:
			c.Status = "new"
		case had && !has:
			c.Status = "deleted"
		case !had && !has:
			continue
		}
		if c.Status != "deleted" {
			c.Lines = DescribeProfile(old, cur)
			if c.Status == "changed" && len(c.Lines) == 0 {
				continue
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// DescribeProfile lists what turning one expanded profile into another changes: app lines
// added and removed, then settings app by app with the changed lines or values.
func DescribeProfile(old, cur map[string][]byte) []string {
	var out []string
	listDiff := func(rel, suffix string) {
		removed, added := listChanges(old[rel], cur[rel])
		for _, l := range removed {
			out = append(out, "- "+l+suffix)
		}
		for _, l := range added {
			note := suffix
			if x, err := manifest.ParseLine(l); err == nil && x.Kind == "tap" && !strings.HasPrefix(strings.ToLower(x.Name), "homebrew/") {
				note += " (third-party tap)"
			}
			out = append(out, "+ "+l+note)
		}
	}
	listDiff("heron.txt", "")
	var machines []string
	ids := map[string]bool{}
	for _, m := range []map[string][]byte{old, cur} {
		for rel := range m {
			if strings.HasPrefix(rel, "machines/") {
				machines = append(machines, rel)
			}
			if strings.HasPrefix(rel, "settings/") {
				ids[strings.SplitN(rel, "/", 3)[1]] = true
			}
		}
	}
	sort.Strings(machines)
	for i, rel := range machines {
		if i == 0 || machines[i-1] != rel {
			listDiff(rel, " (only on "+strings.TrimSuffix(path.Base(rel), ".txt")+")")
		}
	}
	if !bytes.Equal(old["app-settings.toml"], cur["app-settings.toml"]) {
		out = append(out, "~ custom settings locations")
	}
	var sorted []string
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Strings(sorted)
	for _, id := range sorted {
		prefix := "settings/" + id + "/"
		of, cf := within(old, prefix), within(cur, prefix)
		added, changed, removed := changes(of, cf)
		if len(added)+len(changed)+len(removed) == 0 {
			continue
		}
		switch {
		case len(of) == 0:
			out = append(out, "+ "+id+" settings")
		case len(cf) == 0:
			out = append(out, "- "+id+" settings")
			continue
		default:
			out = append(out, "~ "+id+" settings")
		}
		for _, rel := range removed {
			out = append(out, "    - "+location(rel))
		}
		for _, rel := range added {
			out = append(out, "    + "+location(rel)+risk(rel))
		}
		for _, rel := range changed {
			out = append(out, "    ~ "+location(rel)+risk(rel))
			for _, l := range DescribeFile(rel, of[rel], cf[rel]) {
				out = append(out, "        "+l)
			}
		}
	}
	return out
}

// DescribeFile lists the changed values of a JSON or plist file, or the changed lines of
// any other file, at most maxDetail of them.
func DescribeFile(rel string, old, cur []byte) []string {
	var out []string
	if structured(rel, old) && structured(rel, cur) {
		a, b := settingValues(rel, old), settingValues(rel, cur)
		keys := map[string]bool{}
		for k := range a {
			keys[k] = true
		}
		for k := range b {
			keys[k] = true
		}
		var sorted []string
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			x, xok := a[k]
			y, yok := b[k]
			switch {
			case !xok:
				out = append(out, "+ "+k+" = "+short(y))
			case !yok:
				out = append(out, "- "+k)
			case x != y:
				out = append(out, "~ "+k+": "+short(x)+" → "+short(y))
			}
		}
	} else {
		for _, l := range lineChanges(old, cur) {
			if strings.TrimSpace(l[1:]) != "" {
				out = append(out, l[:2]+short(l[2:]))
			}
		}
	}
	if len(out) > maxDetail {
		out = append(out[:maxDetail], fmt.Sprintf("… %d more", len(out)-maxDetail))
	}
	return out
}

// listChanges compares two app lists, ignoring blank lines and comments.
func listChanges(old, cur []byte) (removed, added []string) {
	set := func(b []byte) (map[string]bool, []string) {
		m := map[string]bool{}
		var order []string
		for _, l := range lines(b) {
			if s := strings.TrimSpace(l); s != "" && !strings.HasPrefix(s, "#") && !m[s] {
				m[s] = true
				order = append(order, s)
			}
		}
		return m, order
	}
	a, ao := set(old)
	b, bo := set(cur)
	for _, l := range ao {
		if !b[l] {
			removed = append(removed, l)
		}
	}
	for _, l := range bo {
		if !a[l] {
			added = append(added, l)
		}
	}
	return
}

func within(files map[string][]byte, prefix string) map[string][]byte {
	out := map[string][]byte{}
	for rel, d := range files {
		if strings.HasPrefix(rel, prefix) {
			out[rel] = d
		}
	}
	return out
}

// Location names a saved settings file (settings/<id>/...) the way the Mac knows it:
// ~/.zshrc, the preferences of com.example.app, or a database.
func Location(rel string) string { return location(rel) }

func location(rel string) string {
	parts := strings.SplitN(rel, "/", 3)
	if len(parts) < 3 {
		return rel
	}
	inner := parts[2]
	switch {
	case strings.HasPrefix(inner, "home/"):
		return "~/" + strings.TrimPrefix(inner, "home/")
	case strings.HasPrefix(inner, "defaults/"):
		return "preferences " + strings.TrimSuffix(strings.TrimPrefix(inner, "defaults/"), ".plist")
	case strings.HasPrefix(inner, "sqlite/"):
		return "~/" + strings.TrimSuffix(strings.TrimPrefix(inner, "sqlite/"), ".json") + " (database)"
	case inner == "extensions.txt":
		return "extensions"
	case inner == "exclude.txt":
		return "skipped settings"
	}
	return inner
}

func risk(rel string) string {
	if script(rel) {
		return " (runs as code)"
	}
	return ""
}

// PrintChanges writes changes as plain text: + green, - red.
func PrintChanges(w interface{ Write([]byte) (int, error) }, changes []ProfileChange) {
	for _, c := range changes {
		switch c.Status {
		case "new":
			fmt.Fprintln(w, ui.OK("Profile "+c.Profile+" (new)"))
		case "deleted":
			fmt.Fprintln(w, ui.Bad("Profile "+c.Profile+" (deleted)"))
			continue
		default:
			fmt.Fprintln(w, ui.Name("Profile "+c.Profile))
		}
		for _, l := range c.Lines {
			fmt.Fprintln(w, "  "+colorLine(l))
		}
	}
}

func colorLine(l string) string {
	t := strings.TrimLeft(l, " ")
	if t == "" {
		return l
	}
	switch t[:1] {
	case "+":
		return ui.OK(l)
	case "-":
		return ui.Bad(l)
	case "~":
		return ui.Warn(l)
	}
	return ui.Dim(l)
}
