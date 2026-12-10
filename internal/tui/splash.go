package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/lipgloss"
)

// circle is the one loader heron uses on every screen: a quarter arc going round.
var circle = spinner.Spinner{Frames: []string{"◜", "◠", "◝", "◞", "◡", "◟"}, FPS: time.Second / 10}

func newLoader() spinner.Model {
	return spinner.New(spinner.WithSpinner(circle), spinner.WithStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("6"))))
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

// loaderView is the full-screen loader: a spinner with the current step, and a progress bar.
func loaderView(spin string, width, height, step, total int, label string, seconds int) string {
	status := fmt.Sprintf("%s %s… %d/%d", spin, label, step+1, total)
	if seconds > 0 {
		status += fmt.Sprintf(" · %ds", seconds)
	}
	bar := lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Render(progressBar(step, total, 30))
	body := lipgloss.JoinVertical(lipgloss.Center, status, "", bar)
	if width <= 0 || height <= 0 {
		return body
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, body)
}
