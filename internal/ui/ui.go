// Package ui colours command-line output. Colours are dropped automatically when output
// is not a terminal or NO_COLOR is set.
package ui

import (
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var (
	stdout = lipgloss.NewRenderer(os.Stdout)
	stderr = lipgloss.NewRenderer(os.Stderr)
)

func init() {
	if os.Getenv("NO_COLOR") != "" {
		stdout.SetColorProfile(termenv.Ascii)
		stderr.SetColorProfile(termenv.Ascii)
	}
}

func style(r *lipgloss.Renderer) lipgloss.Style { return r.NewStyle() }

// Warn is a heading for something that needs attention.
func Warn(s string) string { return style(stdout).Foreground(lipgloss.Color("3")).Bold(true).Render(s) }

// OK marks something that worked.
func OK(s string) string { return style(stdout).Foreground(lipgloss.Color("2")).Render(s) }

// Bad marks something that failed or was skipped.
func Bad(s string) string { return style(stdout).Foreground(lipgloss.Color("1")).Render(s) }

// Name highlights a name the user acts on, such as a tap or an app.
func Name(s string) string { return style(stdout).Foreground(lipgloss.Color("6")).Bold(true).Render(s) }

// Dim is for secondary detail.
func Dim(s string) string { return style(stdout).Faint(true).Render(s) }

// ErrPrefix is the "Error:" label for errors printed to standard error.
func ErrPrefix() string {
	return style(stderr).Foreground(lipgloss.Color("1")).Bold(true).Render("Error:")
}
