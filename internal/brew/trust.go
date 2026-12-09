package brew

import (
	"encoding/json"
	"github.com/themarinafoundry/heron/internal/manifest"
	"strings"
)

// Trust is Homebrew's own trust store (`brew trust --json=v1`, Homebrew 6+).
// Non-official taps, and formulae or casks from them, only load once trusted.
// Trust is per Mac: heron reads it here and never copies it between Macs.
type Trust struct {
	Taps, Formulae, Casks map[string]bool
	// Legacy is set when this Homebrew has no trust store, so nothing needs trusting.
	Legacy bool
}

// LoadTrust reads the trust store. A Homebrew without `brew trust` predates
// tap trust, so everything is treated as trusted.
func LoadTrust(r Runner, bin string) Trust {
	out, err := r.Run(bin, "trust", "--json=v1")
	if err != nil {
		return Trust{Legacy: true}
	}
	t, err := ParseTrust(out)
	if err != nil {
		return Trust{Legacy: true}
	}
	return t
}

func ParseTrust(b []byte) (Trust, error) {
	var raw struct {
		Taps     []string `json:"taps"`
		Formulae []string `json:"formulae"`
		Casks    []string `json:"casks"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Trust{}, err
	}
	set := func(xs []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range xs {
			m[strings.ToLower(x)] = true
		}
		return m
	}
	return Trust{Taps: set(raw.Taps), Formulae: set(raw.Formulae), Casks: set(raw.Casks)}, nil
}

// TapOf returns "user/repo" for a fully qualified "user/repo/name", else "".
func TapOf(name string) string {
	p := strings.Split(name, "/")
	if len(p) < 3 {
		return ""
	}
	return p[0] + "/" + p[1]
}

func official(tap string) bool { return strings.HasPrefix(strings.ToLower(tap), "homebrew/") }

// TapTrusted reports whether formulae and casks from tap may load.
func (t Trust) TapTrusted(tap string) bool {
	return t.Legacy || tap == "" || official(tap) || t.Taps[strings.ToLower(tap)]
}

// ItemTrusted reports whether a fully qualified formula or cask is trusted on its own,
// without its whole tap being trusted (e.g. `brew trust --cask stablyai/orca/orca`).
func (t Trust) ItemTrusted(e manifest.Entry) bool {
	n := strings.ToLower(e.Name)
	switch e.Kind {
	case "brew":
		return t.Formulae[n]
	case "cask":
		return t.Casks[n]
	}
	return false
}

// Trusted reports whether Homebrew will load this entry on this Mac.
func (t Trust) Trusted(e manifest.Entry) bool {
	switch e.Kind {
	case "tap":
		return t.TapTrusted(e.Name)
	case "brew", "cask":
		tap := TapOf(e.Name)
		return t.TapTrusted(tap) || t.ItemTrusted(e)
	}
	return true
}
