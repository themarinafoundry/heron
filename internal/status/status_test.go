package status

import (
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"github.com/themarinafoundry/heron/internal/testhelper"
	"testing"
)

func fake(t *testing.T) *testhelper.Runner {
	return &testhelper.Runner{T: t, Fixtures: map[string]string{"leaves --installed-on-request": "leaves", "list --cask": "casks", "list --formula": "formula", "tap": "taps"}}
}
func TestPlan(t *testing.T) {
	r := fake(t)
	es := []manifest.Entry{{Kind: "tap", Name: "mongodb/brew"}, {Kind: "brew", Name: "mongodb/brew/mongodb-community"}, {Kind: "cask", Name: "t3-code"}, {Kind: "brew", Name: "other/tap/foo"}}
	apps := []scan.App{{Cask: &scan.Cask{Token: "t3-code"}, Prediction: "adopt OK"}}
	got, err := Plan(r, "brew", es, brew.Trust{}, apps)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"needs trust", "installed", "installed outside Homebrew", "blocked (tap not trusted)"}
	for i, w := range want {
		if got[i].Status != w {
			t.Errorf("%d: %q", i, got[i].Status)
		}
	}
	// Trust comes from Homebrew's own store, so a tap trusted there is not flagged.
	tr, _ := brew.ParseTrust([]byte(`{"taps":["mongodb/brew"],"formulae":["other/tap/foo"],"casks":[]}`))
	got, err = Plan(fake(t), "brew", es, tr, apps)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"trusted", "installed", "installed outside Homebrew", "missing"}
	for i, w := range want {
		if got[i].Status != w {
			t.Errorf("%d: %q", i, got[i].Status)
		}
	}
}
