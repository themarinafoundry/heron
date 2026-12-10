package brew

import (
	"reflect"
	"testing"

	"github.com/themarinafoundry/heron/internal/manifest"
)

func TestWithTaps(t *testing.T) {
	all := []manifest.Entry{
		{Kind: "tap", Name: "mongodb/brew"},
		{Kind: "tap", Name: "oven-sh/bun"},
		{Kind: "tap", Name: "unused/tap"},
		{Kind: "brew", Name: "mongodb/brew/mongodb-community"},
		{Kind: "brew", Name: "oven-sh/bun/bun"},
		{Kind: "cask", Name: "ghostty"},
	}
	got := WithTaps([]manifest.Entry{all[3], all[5]}, all)
	want := []manifest.Entry{all[0], all[3], all[5]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// A tap chosen on its own is kept, and not repeated when an app needs it too.
	got = WithTaps([]manifest.Entry{all[2], all[1], all[4]}, all)
	want = []manifest.Entry{all[1], all[2], all[4]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestUninstall(t *testing.T) {
	r := &toolRunner{}
	for _, e := range []manifest.Entry{
		{Kind: "cask", Name: "ghostty"},
		{Kind: "brew", Name: "redis", Service: true},
		{Kind: "brew", Name: "jq"},
		{Kind: "tap", Name: "oven-sh/bun"},
	} {
		if err := Uninstall(r, "brew", e); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"! brew uninstall --cask ghostty",
		"! brew services stop redis",
		"! brew uninstall --formula redis",
		"! brew uninstall --formula jq",
		"! brew untap oven-sh/bun",
	}
	if !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("calls %q, want %q", r.calls, want)
	}
	if err := Uninstall(r, "brew", manifest.Entry{Kind: "npm", Name: "pnpm"}); err == nil || UninstallHint(manifest.Entry{Kind: "npm", Name: "pnpm"}) != "npm uninstall -g pnpm" {
		t.Fatalf("npm: err %v", err)
	}
	if UninstallHint(manifest.Entry{Kind: "cask", Name: "x"}) != "" {
		t.Fatal("cask should be handled by Homebrew")
	}
}
