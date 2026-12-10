package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Every screen leaves with "q Quit"; Esc is only ever "Back". No Exit, Cancel or Stop.
func TestQuitLabelsAreConsistent(t *testing.T) {
	sync := SyncPane{width: 120, height: 24}
	setup := SyncPane{width: 120, height: 24, setup: true}
	views := map[string]string{
		"home":       homeFixture(t).View(),
		"sync":       sync.View(),
		"sync setup": setup.View(),
		"picker":     chooser{title: "Pick", choices: []Choice{{Text: "a"}}, width: 120, height: 10}.View(),
	}
	for name, v := range views {
		v = ansi.Strip(v)
		if !strings.Contains(v, "q Quit") {
			t.Errorf("%s: no q Quit in %q", name, v)
		}
		for _, bad := range []string{"Exit", "exit", "Cancel", "cancel", "Q Quit", "q/Esc", "Esc Quit", "Stop"} {
			if strings.Contains(v, bad) {
				t.Errorf("%s: %q in %q", name, bad, v)
			}
		}
	}
}
