package brew

import (
	"reflect"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/manifest"
)

func TestUntrustedTapsGroupsByTap(t *testing.T) {
	trust := Trust{Taps: map[string]bool{"trusted/tap": true}, Casks: map[string]bool{"solo/tap/app": true}}
	es := []manifest.Entry{
		{Kind: "tap", Name: "mongodb/brew"},
		{Kind: "tap", Name: "openai/tools"},
		{Kind: "brew", Name: "mongodb/brew/mongodb-community"},
		{Kind: "cask", Name: "stablyai/orca/orca"},
		{Kind: "brew", Name: "trusted/tap/x"},
		{Kind: "cask", Name: "solo/tap/app"}, // trusted on its own
		{Kind: "cask", Name: "zed"},          // official
	}
	taps, items := UntrustedTaps(trust, es)
	if want := []string{"mongodb/brew", "openai/tools", "stablyai/orca"}; !reflect.DeepEqual(taps, want) {
		t.Fatal(taps)
	}
	if !reflect.DeepEqual(items["mongodb/brew"], []string{"mongodb/brew/mongodb-community"}) || len(items["openai/tools"]) != 0 {
		t.Fatal(items)
	}
}

func TestOfferTrustAnswers(t *testing.T) {
	taps := []string{"a/one", "b/two", "c/three", "d/four"}
	// y trusts a/one, n skips b/two, a trusts the rest without asking again.
	answer(t, "y\nn\na\n")
	r := &toolRunner{}
	left := OfferTrust(r, "brew", taps, map[string][]string{})
	if !reflect.DeepEqual(left, []string{"b/two"}) {
		t.Fatal(left)
	}
	if got := strings.Join(r.calls, ", "); got != "! brew trust --tap a/one, ! brew trust --tap c/three, ! brew trust --tap d/four" {
		t.Fatal(got)
	}
	answer(t, "q\n")
	r = &toolRunner{}
	if left := OfferTrust(r, "brew", taps, nil); len(left) != 4 || len(r.calls) != 0 {
		t.Fatal(left, r.calls)
	}
}

func TestTapSource(t *testing.T) {
	if got := TapSource("oven-sh/bun"); got != "https://github.com/oven-sh/homebrew-bun" {
		t.Fatal(got)
	}
	if got := TapSource("x/homebrew-y"); got != "https://github.com/x/homebrew-y" {
		t.Fatal(got)
	}
}
