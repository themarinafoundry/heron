package tui

import (
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/lipgloss"
)

// circle is the one loader heron uses on every screen: a quarter arc going round.
var circle = spinner.Spinner{Frames: []string{"◜", "◠", "◝", "◞", "◡", "◟"}, FPS: time.Second / 10}

func newLoader() spinner.Model {
	return spinner.New(spinner.WithSpinner(circle), spinner.WithStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("6"))))
}

// loaderView is the full-screen loader: the circle alone, centred.
func loaderView(spin string, width, height int) string {
	if width <= 0 || height <= 0 {
		return spin
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, spin)
}
