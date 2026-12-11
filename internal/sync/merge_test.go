package sync

import (
	"bytes"
	"reflect"
	"slices"
	"testing"
)

func TestMerge3(t *testing.T) {
	const settings = "settings/zed/home/.config/zed/settings.json"
	tests := []struct {
		name                string
		base, local, remote map[string]string
		want                map[string]string
		conflicts           []string
	}{
		{name: "empty inputs"},
		{name: "unchanged", base: map[string]string{settings: "base"}, local: map[string]string{settings: "base"}, remote: map[string]string{settings: "base"}, want: map[string]string{settings: "base"}},
		{name: "changed locally", base: map[string]string{settings: "base"}, local: map[string]string{settings: "local"}, remote: map[string]string{settings: "base"}, want: map[string]string{settings: "local"}},
		{name: "changed remotely", base: map[string]string{settings: "base"}, local: map[string]string{settings: "base"}, remote: map[string]string{settings: "remote"}, want: map[string]string{settings: "remote"}},
		{name: "same change on both sides", base: map[string]string{settings: "base"}, local: map[string]string{settings: "changed"}, remote: map[string]string{settings: "changed"}, want: map[string]string{settings: "changed"}},
		{name: "added locally", local: map[string]string{settings: "local"}, want: map[string]string{settings: "local"}},
		{name: "added remotely", remote: map[string]string{settings: "remote"}, want: map[string]string{settings: "remote"}},
		{name: "same addition on both sides", local: map[string]string{settings: "new"}, remote: map[string]string{settings: "new"}, want: map[string]string{settings: "new"}},
		{name: "empty file is an addition", local: map[string]string{settings: ""}, want: map[string]string{settings: ""}},
		{name: "deleted locally unchanged remotely", base: map[string]string{settings: "base"}, remote: map[string]string{settings: "base"}},
		{name: "deleted remotely unchanged locally", base: map[string]string{settings: "base"}, local: map[string]string{settings: "base"}},
		{name: "deleted on both sides", base: map[string]string{settings: "base"}},
		{name: "deleted locally modified remotely", base: map[string]string{settings: "base"}, remote: map[string]string{settings: "remote"}, conflicts: []string{settings}},
		{name: "deleted remotely modified locally", base: map[string]string{settings: "base"}, local: map[string]string{settings: "local"}, conflicts: []string{settings}},
		{name: "different settings changes", base: map[string]string{settings: `{"theme":"base"}`}, local: map[string]string{settings: `{"theme":"local"}`}, remote: map[string]string{settings: `{"theme":"remote"}`}, conflicts: []string{settings}},
		{
			name:   "sorted conflicts alongside merged file",
			base:   map[string]string{"z.txt": "base", "a.txt": "base", settings: "base", "kept.txt": "base"},
			local:  map[string]string{"z.txt": "local", "a.txt": "local", settings: "local", "kept.txt": "local"},
			remote: map[string]string{"z.txt": "remote", "a.txt": "remote", settings: "remote", "kept.txt": "base"},
			want:   map[string]string{"kept.txt": "local"},
			conflicts: []string{
				"a.txt", settings, "z.txt",
			},
		},
	}
	toBytes := func(files map[string]string) map[string][]byte {
		out := map[string][]byte{}
		for p, content := range files {
			out[p] = []byte(content)
		}
		return out
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, conflicts := merge3(toBytes(tt.base), toBytes(tt.local), toBytes(tt.remote))
			if want := toBytes(tt.want); !reflect.DeepEqual(got, want) {
				t.Errorf("merge3 files = %q, want %q", got, want)
			}
			if !slices.Equal(conflicts, tt.conflicts) {
				t.Errorf("merge3 conflicts = %q, want %q", conflicts, tt.conflicts)
			}
		})
	}
}

func TestMerge3ListFiles(t *testing.T) {
	for _, rel := range []string{"heron.txt", "machines/work.txt", "settings/zed/exclude.txt"} {
		for _, tt := range []struct {
			name                string
			base, local, remote string
			deleteLocal         bool
			deleteRemote        bool
			want                string
		}{
			{
				name:   "different changes preserve local order and merge additions",
				base:   "first\nremoved-remotely\nlast\nremoved-locally\n",
				local:  "last\nremoved-remotely\nfirst\nlocal-added\nshared-added\n",
				remote: "first\nlast\nremoved-locally\nshared-added\nremote-added\nremote-added\n\n",
				want:   "last\nfirst\nlocal-added\nshared-added\nremote-added\n",
			},
			{name: "local deletion remote modification", base: "old\n", remote: "old\nnew\n", deleteLocal: true, want: "new\n"},
			{name: "remote deletion local modification", base: "old\n", local: "old\nnew\n", deleteRemote: true, want: "new\n"},
		} {
			t.Run(rel+"/"+tt.name, func(t *testing.T) {
				local, remote := map[string][]byte{}, map[string][]byte{}
				if !tt.deleteLocal {
					local[rel] = []byte(tt.local)
				}
				if !tt.deleteRemote {
					remote[rel] = []byte(tt.remote)
				}
				got, conflicts := merge3(map[string][]byte{rel: []byte(tt.base)}, local, remote)
				if len(conflicts) != 0 {
					t.Errorf("merge3 conflicts = %q, want none", conflicts)
				}
				if len(got) != 1 || !bytes.Equal(got[rel], []byte(tt.want)) {
					t.Errorf("merge3 files = %q, want {%q: %q}", got, rel, tt.want)
				}
			})
		}
	}
}

func TestMergeLines(t *testing.T) {
	tests := []struct {
		name                string
		base, local, remote string
		want                string
	}{
		{name: "empty inputs"},
		{name: "local order preserved", base: "a\nb\n", local: "b\na\n", remote: "a\nb\n", want: "b\na\n"},
		{name: "remote removal dropped", base: "a\nb\nc\n", local: "c\nb\na\nlocal\n", remote: "a\nc\n", want: "c\na\nlocal\n"},
		{name: "local removal not restored", base: "a\nb\n", local: "b\n", remote: "a\nb\nremote\n", want: "b\nremote\n"},
		{name: "remote additions appended once", base: "a\n", local: "a\nlocal\n", remote: "a\nremote\nremote\nother\n", want: "a\nlocal\nremote\nother\n"},
		{name: "shared addition kept once", base: "a\n", local: "a\nshared\nlocal\n", remote: "a\nshared\nremote\n", want: "a\nshared\nlocal\nremote\n"},
		{name: "all lines removed", base: "a\n", local: "a\n"},
		{name: "missing newline normalized", local: "a", remote: "b", want: "a\nb\n"},
		{name: "extra trailing newlines normalized", local: "a\n\n\n", remote: "b\n\n", want: "a\nb\n"},
		{name: "CRLF normalized", base: "a\r\nb\r\n", local: "b\r\na\r\n", remote: "a\r\nb\r\nc\r\n", want: "b\na\nc\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeLines([]byte(tt.base), []byte(tt.local), []byte(tt.remote)); !bytes.Equal(got, []byte(tt.want)) {
				t.Errorf("mergeLines() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListFile(t *testing.T) {
	for _, tt := range []struct {
		rel  string
		want bool
	}{
		{"heron.txt", true},
		{"machines/work.txt", true},
		{"settings/zed/exclude.txt", true},
		{"settings/zed/home/.config/zed/settings.json", false},
		{"app-settings.toml", false},
		{"profiles/default.json", false},
		{"settings/vscode/extensions.txt", false},
		{"settings/zed/heron.txt", false},
		{"settings/zed/exclude.txt.bak", false},
		{"machines-other/work.txt", false},
		{"", false},
	} {
		t.Run(tt.rel, func(t *testing.T) {
			if got := listFile(tt.rel); got != tt.want {
				t.Errorf("listFile(%q) = %v, want %v", tt.rel, got, tt.want)
			}
		})
	}
}
