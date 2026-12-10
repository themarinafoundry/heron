package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestLoaderIsTheCircleAlone(t *testing.T) {
	out := loaderView(newLoader().View(), 80, 24)
	plain := strings.TrimSpace(ansi.Strip(out))
	if len([]rune(plain)) != 1 || !strings.ContainsAny(plain, "◜◠◝◞◡◟") {
		t.Fatalf("loader shows more than the circle: %q", plain)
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
}
