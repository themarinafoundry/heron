package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestLoaderView(t *testing.T) {
	out := loaderView("⠋", 80, 24, 1, 3, "Looking at Homebrew and /Applications", 4)
	plain := ansi.Strip(out)
	for _, want := range []string{"⠋ Looking at Homebrew and /Applications… 2/3 · 4s", "█", "░"} {
		if !strings.Contains(plain, want) {
			t.Fatal(want, "\n"+plain)
		}
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 24 {
		t.Fatalf("height %d", len(lines))
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 80 {
			t.Fatalf("too wide: %q", l)
		}
	}
	if progressBar(0, 3, 24) == progressBar(1, 3, 24) || ansi.StringWidth(progressBar(2, 3, 24)) != 24 {
		t.Fatal("progress bar")
	}
}
