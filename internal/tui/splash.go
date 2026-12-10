package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// heronArt is a heron standing in water, facing right. The last line is the water; it is
// redrawn every frame around the legs so the ripples drift past.
var heronArt = []string{
	`               __`,
	`              (o >========-`,
	`               \\`,
	`                ))`,
	`               //`,
	`       __.---''  '.`,
	`     <'__          \`,
	`         '--.___.-'`,
	`              ||`,
	`              ||`,
}

const (
	heronWater = 26 // width of the water line
	heronLegs  = 14 // column of the legs in the water line
	ripples    = "~  ~~ ~   ~~~ ~  ~ ~~  "
)

// heronFrame draws the heron for animation frame n: ripples shift by one column per
// frame, and the heron blinks briefly every few seconds.
func heronFrame(n int) []string {
	art := append([]string(nil), heronArt...)
	if n%30 >= 28 {
		art[1] = strings.Replace(art[1], "(o >", "(- >", 1)
	}
	water := make([]byte, heronWater)
	for i := range water {
		switch {
		case i == heronLegs || i == heronLegs+1:
			water[i] = '|'
		case i == heronLegs-1 || i == heronLegs+2:
			// a ring of disturbed water around the legs, pulsing
			water[i] = " ~"[n/4%2]
		default:
			water[i] = ripples[(i+n)%len(ripples)]
		}
	}
	return append(art, string(water))
}

// progressBar draws done of total steps, with the running step half filled.
func progressBar(done, total, width int) string {
	if total <= 0 || width <= 0 {
		return ""
	}
	full := done * width / total
	half := 0
	if done < total {
		half = max(1, width/(2*total))
	}
	return strings.Repeat("█", full) + strings.Repeat("▓", half) + strings.Repeat("░", max(0, width-full-half))
}

// heronSplash is the full-screen loader: the animated heron, the step, and a progress bar.
func heronSplash(frame, width, height, step, total int, label string, seconds int) string {
	water := lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	bird := lipgloss.NewStyle().Foreground(lipgloss.Color("7"))
	art := heronFrame(frame)
	lines := make([]string, len(art))
	for i, l := range art {
		if i == len(art)-1 {
			lines[i] = water.Render(l)
		} else {
			lines[i] = bird.Render(l)
		}
	}
	// Pad every art line to one width so centring keeps the heron's shape.
	block := lipgloss.NewStyle().Width(heronWater + 2).Render(strings.Join(lines, "\n"))
	title := lipgloss.NewStyle().Bold(true).Render("heron")
	status := fmt.Sprintf("%s… (%d/%d)", label, step+1, total)
	if seconds > 0 {
		status += fmt.Sprintf(" %ds", seconds)
	}
	bar := lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(progressBar(step, total, 24))
	body := lipgloss.JoinVertical(lipgloss.Center, block, "", title, "", status, bar)
	if width <= 0 || height <= 0 {
		return body
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, body)
}
