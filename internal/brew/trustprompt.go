package brew

import (
	"fmt"
	"sort"
	"strings"

	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/ui"
)

// TapSource is where a tap's code lives, so the user can look before trusting it.
func TapSource(tap string) string {
	user, repo, ok := strings.Cut(tap, "/")
	if !ok {
		return ""
	}
	return "https://github.com/" + user + "/homebrew-" + strings.TrimPrefix(repo, "homebrew-")
}

// UntrustedTaps groups the entries Homebrew won't load on this Mac by the tap they need.
func UntrustedTaps(t Trust, entries []manifest.Entry) (taps []string, items map[string][]string) {
	items = map[string][]string{}
	for _, x := range entries {
		if t.Trusted(x) {
			continue
		}
		tap := x.Name
		if x.Kind != "tap" {
			tap = TapOf(x.Name)
		}
		tap = strings.ToLower(tap)
		if _, seen := items[tap]; !seen {
			taps = append(taps, tap)
			items[tap] = nil
		}
		if x.Kind != "tap" {
			items[tap] = append(items[tap], x.Name)
		}
	}
	sort.Strings(taps)
	return taps, items
}

// OfferTrust lists untrusted taps and asks about each one, trusting those the user
// accepts with `brew trust --tap`. It returns the taps left untrusted.
func OfferTrust(r Runner, bin string, taps []string, items map[string][]string) []string {
	fmt.Println(ui.Warn("Homebrew doesn't trust these taps on this Mac yet:"))
	width := 0
	for _, tap := range taps {
		width = max(width, len(tap))
	}
	for _, tap := range taps {
		what := "tap only"
		if len(items[tap]) > 0 {
			what = strings.Join(items[tap], ", ")
		}
		fmt.Printf("  %s%s  %s\n      %s\n", ui.Name(tap), strings.Repeat(" ", width-len(tap)), what, ui.Dim(TapSource(tap)))
	}
	fmt.Println(ui.Dim("Trusting a tap lets Homebrew install and run its formulae and casks on this Mac. Look at the source first if you don't know it."))
	var left []string
	all := false
	for i, tap := range taps {
		if !all {
			switch ReadAnswer(fmt.Sprintf("Trust %s? [y/N, a = all, q = stop] ", ui.Name(tap))) {
			case "y", "yes":
			case "a", "all":
				all = true
			case "q", "quit", "stop":
				left = append(left, taps[i:]...)
				return left
			default:
				fmt.Println("  " + ui.Bad("skipped ") + tap)
				left = append(left, tap)
				continue
			}
		}
		if err := r.Interactive(bin, "trust", "--tap", tap); err != nil {
			fmt.Println("  " + ui.Bad("could not trust ") + tap + ": " + err.Error())
			left = append(left, tap)
			continue
		}
		fmt.Println("  " + ui.OK("✓ trusted ") + tap)
	}
	return left
}
