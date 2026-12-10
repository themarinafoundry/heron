package sync

import (
	"bytes"
	"fmt"
	"path"
	"sort"
	"strings"
)

// filesAt expands the active profile at a revision, including older repository layouts.
func (e *Engine) filesAt(rev string) (map[string][]byte, error) {
	return e.profileAt(rev, e.activeFile())
}

// profileDataAt reads a profile at a revision, following the default profile's old path.
func (e *Engine) profileDataAt(rev, file string) []byte {
	data := e.show(rev, file)
	if data == nil && file == defaultProfileFile {
		data = e.show(rev, legacyProfileFile)
	}
	return data
}

// profileAt expands one profile file at a revision. A missing profile is empty, except
// that the default also falls back to the files tracked by folder-layout repositories.
func (e *Engine) profileAt(rev, file string) (map[string][]byte, error) {
	if rev == "" {
		return map[string][]byte{}, nil
	}
	if data := e.profileDataAt(rev, file); data != nil {
		files, err := e.expand(data)
		if err != nil {
			return nil, fmt.Errorf("%s at %.7s: %w", file, rev, err)
		}
		return files, nil
	}
	if file != defaultProfileFile {
		return map[string][]byte{}, nil
	}
	names, err := e.git("ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, name := range strings.Split(names, "\x00") {
		if name != "" && managed(name) {
			out[name] = e.show(rev, name)
		}
	}
	return out, nil
}

// listFile reports files that are sets of lines, which merge line by line.
func listFile(rel string) bool {
	return rel == "heron.txt" || strings.HasPrefix(rel, "machines/") || path.Base(rel) == "exclude.txt"
}

// mergeLines keeps local's lines and order, drops lines remote removed, and appends
// lines remote added.
func mergeLines(base, local, remote []byte) []byte {
	in := func(b []byte) map[string]bool {
		m := map[string]bool{}
		for _, l := range lines(b) {
			m[l] = true
		}
		return m
	}
	baseSet, localSet, remoteSet := in(base), in(local), in(remote)
	var out []string
	for _, l := range lines(local) {
		if baseSet[l] && !remoteSet[l] && strings.TrimSpace(l) != "" {
			continue // removed on the other Mac
		}
		out = append(out, l)
	}
	for _, l := range lines(remote) {
		if !baseSet[l] && !localSet[l] {
			out = append(out, l)
			localSet[l] = true
		}
	}
	return joinLines(out)
}

// merge3 combines both Macs' changes since base, file by file. A file changed differently
// on both sides is a conflict, except list files, whose lines are merged.
func merge3(base, local, remote map[string][]byte) (map[string][]byte, []string) {
	paths := map[string]bool{}
	for _, m := range []map[string][]byte{base, local, remote} {
		for p := range m {
			paths[p] = true
		}
	}
	same := func(a, b map[string][]byte, p string) bool {
		x, xok := a[p]
		y, yok := b[p]
		return xok == yok && bytes.Equal(x, y)
	}
	out := map[string][]byte{}
	var conflicts []string
	for p := range paths {
		var pick map[string][]byte
		switch {
		case same(local, remote, p), same(base, remote, p):
			pick = local
		case same(base, local, p):
			pick = remote
		case listFile(p):
			out[p] = mergeLines(base[p], local[p], remote[p])
			continue
		default:
			conflicts = append(conflicts, p)
			continue
		}
		if d, ok := pick[p]; ok {
			out[p] = d
		}
	}
	sort.Strings(conflicts)
	return out, conflicts
}
