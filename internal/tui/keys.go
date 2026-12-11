package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func moveCursor(pos, n, page int, k string) int {
	if n == 0 {
		return 0
	}
	switch k {
	case "up", "k":
		pos--
	case "down", "j":
		pos++
	case "pgup":
		pos -= page
	case "pgdown":
		pos += page
	case "home", "g":
		pos = 0
	case "end", "G":
		pos = n - 1
	}
	if pos < 0 {
		pos = 0
	}
	if pos >= n {
		pos = n - 1
	}
	return pos
}

// footer renders one line of key hints in display order, Mole style. The first
// hint (movement) and the last (Quit or Back) always stay; when the line is too
// wide, hints are dropped from just before the last one.
func footer(width int, hints ...string) string {
	if width <= 0 {
		width = 80
	}
	parts := append([]string(nil), hints...)
	for len(parts) > 2 && lipgloss.Width(strings.Join(parts, " | ")) > width {
		parts = append(parts[:len(parts)-2], parts[len(parts)-1])
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color("8")).MaxWidth(width).Render(strings.Join(parts, " | "))
}
