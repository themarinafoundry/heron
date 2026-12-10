package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestHeronFrameAnimates(t *testing.T) {
	a, b := heronFrame(0), heronFrame(1)
	last := len(a) - 1
	if a[last] == b[last] {
		t.Fatal("water did not move")
	}
	for _, f := range [][]string{a, b} {
		if f[last][heronLegs:heronLegs+2] != "||" {
			t.Fatalf("legs moved: %q", f[last])
		}
	}
	if !strings.Contains(heronFrame(29)[1], "(- >") || !strings.Contains(a[1], "(o >") {
		t.Fatal("blink")
	}
	if strings.Join(heronFrame(0)[:last], "") != strings.Join(heronArt, "") {
		t.Fatal("frame changed the heron itself")
	}
}

func TestHeronSplash(t *testing.T) {
	out := heronSplash(3, 80, 24, 1, 3, "Looking at Homebrew and /Applications", 4)
	plain := ansi.Strip(out)
	for _, want := range []string{"(o >========-", "heron", "Looking at Homebrew and /Applications… (2/3) 4s", "█"} {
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
	t.Log("\n" + strings.Join(heronFrame(0), "\n") + "\n\n" + strings.Join(heronFrame(5), "\n"))
}
