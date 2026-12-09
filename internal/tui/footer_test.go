package tui

import (
	"strings"
	"testing"
)

func TestFooterKeepsQuitLast(t *testing.T) {
	wide := footer(200, "↑↓", "x Exclude", "d Diff", "? Help", "Q Quit")
	if !strings.HasSuffix(wide, "Q Quit") || !strings.Contains(wide, "d Diff") {
		t.Fatal(wide)
	}
	narrow := footer(24, "↑↓", "x Exclude", "d Diff", "? Help", "Q Quit")
	if !strings.HasPrefix(narrow, "↑↓") || !strings.HasSuffix(narrow, "Q Quit") || strings.Contains(narrow, "? Help") {
		t.Fatal(narrow)
	}
}
