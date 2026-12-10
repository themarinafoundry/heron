package tui

import (
	"strings"
	"testing"
)

func TestFooterKeepsQuitLast(t *testing.T) {
	wide := footer(200, "↑↓", "x Exclude", "d Diff", "? Help", "q Quit")
	if !strings.HasSuffix(wide, "q Quit") || !strings.Contains(wide, "d Diff") {
		t.Fatal(wide)
	}
	narrow := footer(24, "↑↓", "x Exclude", "d Diff", "? Help", "q Quit")
	if !strings.HasPrefix(narrow, "↑↓") || !strings.HasSuffix(narrow, "q Quit") || strings.Contains(narrow, "? Help") {
		t.Fatal(narrow)
	}
}
