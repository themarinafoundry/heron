package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type Choice struct {
	Text     string
	Selected bool
}
type chooser struct {
	title         string
	choices       []Choice
	cursor        int
	canceled      bool
	width, height int
	help          bool
}

func (m chooser) Init() tea.Cmd { return nil }
func (m chooser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		return m, nil
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		if m.help {
			if k.String() == "?" || k.String() == "esc" || k.String() == "q" {
				m.help = false
			}
			return m, nil
		}
		switch k.String() {
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
			page := m.height - 4
			if page < 1 {
				page = 10
			}
			m.cursor = moveCursor(m.cursor, len(m.choices), page, k.String())
		case "?":
			m.help = true
		case " ":
			if len(m.choices) > 0 {
				m.choices[m.cursor].Selected = !m.choices[m.cursor].Selected
			}
		case "a":
			all := true
			for _, c := range m.choices {
				all = all && c.Selected
			}
			for i := range m.choices {
				m.choices[i].Selected = !all
			}
		case "enter":
			return m, tea.Quit
		case "esc", "ctrl+c", "q":
			m.canceled = true
			return m, tea.Quit
		}
	}
	return m, nil
}
func (m chooser) View() string {
	var b strings.Builder
	fmt.Fprintln(&b, m.title)
	h := m.height - 4
	if h < 1 {
		h = 20
	}
	start := 0
	if m.cursor >= h {
		start = m.cursor - h + 1
	}
	end := start + h
	if end > len(m.choices) {
		end = len(m.choices)
	}
	for i := start; i < end; i++ {
		c := m.choices[i]
		mark := "  "
		if i == m.cursor {
			mark = "> "
		}
		check := "[ ]"
		if c.Selected {
			check = "[x]"
		}
		line := fmt.Sprintf("%s%s %s", mark, check, c.Text)
		if i == m.cursor {
			line = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("238")).Render(line)
		}
		fmt.Fprintln(&b, line)
	}
	if m.help {
		fmt.Fprintln(&b, "↑↓/j/k move | PgUp/PgDn page | Home/End or g/G top/bottom | Space select | a select all | Enter confirm | Esc/q cancel")
	}
	fmt.Fprintln(&b, footer(m.width, "↑↓", "Space Select", "a All", "Enter Confirm", "? Help", "Esc Cancel"))
	return b.String()
}
func Select(choices []Choice) ([]Choice, bool, error) {
	for i := range choices {
		choices[i].Selected = true
	}
	return Pick("Select entries to import", choices)
}

// Pick shows title above the choices and lets the user toggle them; each choice starts
// as its Selected field says. ok is false when the user cancels.
func Pick(title string, choices []Choice) ([]Choice, bool, error) {
	v, err := tea.NewProgram(chooser{title: title, choices: choices}).Run()
	if err != nil {
		return nil, false, err
	}
	m := v.(chooser)
	return m.choices, !m.canceled, nil
}
