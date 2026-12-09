package tui

import (
	"fmt"
	"github.com/themarinafoundry/heron/internal/settings"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type settingsApp struct {
	recipe   recipes.Recipe
	snapshot bool
}
type settingsModel struct {
	apps                      []settingsApp
	items                     []settings.Item
	warnings                  []string
	app, cursor, pane, scroll int
	filter, status            string
	filtering, diffOpen       bool
	diff                      []string
}
type settingsMsg struct {
	kind     string
	app      string
	apps     []settingsApp
	items    []settings.Item
	warnings []string
	diff     []string
	status   string
	err      error
}

func (m Model) loadSettings() tea.Cmd {
	d := m.data
	return func() tea.Msg {
		if d.Settings == nil {
			return settingsMsg{kind: "apps", err: fmt.Errorf("settings unavailable")}
		}
		all, err := recipes.Load(d.Settings.Config)
		if err != nil {
			return settingsMsg{kind: "apps", err: err}
		}
		_ = d.Settings.LoadInstalled(d.Bin)
		var apps []settingsApp
		for _, r := range all {
			tagged := false
			for _, entry := range d.Entries {
				if entry.Settings && entry.Kind == "cask" && strings.EqualFold(filepath.Base(entry.Name), filepath.Base(r.Cask)) {
					tagged = true
					break
				}
			}
			if !tagged && !d.Settings.Installed(r) {
				continue
			}
			dir := filepath.Join(d.Settings.Config, "settings", filepath.Base(r.Cask))
			snapshot := false
			_ = filepath.WalkDir(dir, func(path string, ent os.DirEntry, err error) error {
				if err == nil && !ent.IsDir() && ent.Name() != "exclude.txt" {
					snapshot = true
					return filepath.SkipAll
				}
				return nil
			})
			apps = append(apps, settingsApp{r, snapshot})
		}
		return settingsMsg{kind: "apps", apps: apps}
	}
}
func (m Model) inspectSettings() tea.Cmd {
	if len(m.settings.apps) == 0 {
		return nil
	}
	r, e := m.settings.apps[m.settings.app].recipe, m.data.Settings
	return func() tea.Msg {
		items, warnings, err := e.InspectWithWarnings(r)
		return settingsMsg{kind: "items", app: r.Cask, items: items, warnings: warnings, err: err}
	}
}
func (m Model) updateSettingsMsg(v settingsMsg) (tea.Model, tea.Cmd) {
	if v.err != nil {
		m.settings.status = v.err.Error()
		return m, nil
	}
	switch v.kind {
	case "apps":
		m.settings.apps = v.apps
		if m.settings.app >= len(v.apps) {
			m.settings.app = 0
		}
		m.settings.cursor = 0
		if len(v.apps) == 0 {
			m.settings.items = nil
			m.settings.status = "No installed or +settings apps; add apps: heron settings add <name> <location>"
			return m, nil
		}
		return m, m.inspectSettings()
	case "items":
		if len(m.settings.apps) == 0 || m.settings.apps[m.settings.app].recipe.Cask != v.app {
			return m, nil
		}
		m.settings.items = v.items
		m.settings.warnings = v.warnings
	case "diff":
		m.settings.diff = v.diff
		m.settings.diffOpen = true
		m.settings.scroll = 0
	case "restore-preview":
		m.settings.diff = v.diff
		m.settings.diffOpen = true
		m.settings.scroll = 0
		r := m.settings.apps[m.settings.app].recipe
		e := m.data.Settings
		state := m.data.State
		m.confirm = "Restore " + r.Cask + "? y/N"
		m.action = func() tea.Cmd {
			return func() tea.Msg {
				if r.QuitFirst {
					running, err := e.Running(r)
					if err != nil {
						return settingsMsg{err: err}
					}
					if running {
						return settingsMsg{kind: "done", status: "quit " + r.Cask + " first"}
					}
				}
				plan, err := e.PlanRestore(r)
				if err != nil {
					return settingsMsg{err: err}
				}
				backup, err := e.ApplyRestore(r, state, plan, nil)
				return settingsMsg{kind: "done", status: "backup " + backup, err: err}
			}
		}
	case "capture":
		m.settings.status = v.status
		return m, m.loadSettings()
	case "done":
		m.settings.status = v.status
		m.settings.diffOpen = false
		return m, m.inspectSettings()
	}
	if v.status != "" {
		m.settings.status = v.status
	}
	return m, nil
}
func (m Model) filteredSettings() []settings.Item {
	var out []settings.Item
	for _, it := range m.settings.items {
		if strings.Contains(strings.ToLower(it.Key), strings.ToLower(m.settings.filter)) {
			out = append(out, it)
		}
	}
	return out
}
func (m Model) filteredSettingsApps() []int {
	var indices []int
	for i, a := range m.settings.apps {
		if strings.Contains(strings.ToLower(a.recipe.Cask), strings.ToLower(m.settings.filter)) {
			indices = append(indices, i)
		}
	}
	return indices
}
func diffLines(diffs []settings.SectionDiff, restore bool) []string {
	var lines []string
	for _, s := range diffs {
		lines = append(lines, s.Source)
		if s.Warning != "" {
			lines = append(lines, "  "+s.Warning)
		}
		for _, c := range s.Changes {
			switch c.Kind {
			case '+':
				lines = append(lines, fmt.Sprintf("+ %s = %s", c.Key, c.Repo))
			case '-':
				if restore {
					lines = append(lines, fmt.Sprintf("= %s = %s (local only, kept)", c.Key, c.Local))
				} else {
					lines = append(lines, fmt.Sprintf("- %s = %s", c.Key, c.Local))
				}
			case '~':
				lines = append(lines, fmt.Sprintf("~ %s: %s → %s", c.Key, c.Local, c.Repo))
			}
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "Up to date")
	}
	return lines
}
func (m Model) updateSettingsKey(v tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := &m.settings
	k := v.String()
	if s.diffOpen {
		switch k {
		case "esc", "q":
			s.diffOpen = false
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
			s.scroll = moveCursor(s.scroll, len(s.diff), m.pageSize(), k)
		}
		return m, nil
	}
	if s.filtering {
		switch k {
		case "esc":
			s.filter = ""
			s.filtering = false
		case "enter":
			s.filtering = false
		case "backspace":
			if len(s.filter) > 0 {
				s.filter = s.filter[:len(s.filter)-1]
			}
		default:
			if len(v.Runes) > 0 {
				s.filter += string(v.Runes)
			}
		}
		s.cursor = 0
		if s.pane == 0 {
			indices := m.filteredSettingsApps()
			if len(indices) > 0 {
				s.app = indices[0]
			}
		}
		return m, nil
	}
	if (k == "esc" || k == "q") && s.filter != "" {
		s.filter = ""
		s.cursor = 0
		return m, nil
	}
	switch k {
	case "esc", "q":
		if s.pane == 1 {
			s.pane = 0
			s.cursor = 0
			return m, nil
		}
		if k == "q" {
			return m, tea.Quit
		}
	case "enter":
		if s.pane == 0 && len(s.apps) > 0 {
			s.pane = 1
			s.cursor = 0
			s.filter = ""
			return m, m.inspectSettings()
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
		if s.pane == 0 {
			indices := m.filteredSettingsApps()
			pos := 0
			for i, idx := range indices {
				if idx == s.app {
					pos = i
					break
				}
			}
			if len(indices) > 0 {
				s.app = indices[moveCursor(pos, len(indices), m.pageSize(), k)]
			}
		} else {
			s.cursor = moveCursor(s.cursor, len(m.filteredSettings()), m.pageSize(), k)
		}
	case "/":
		s.filtering = true
	case "r":
		return m, m.loadSettings()
	case "x":
		items := m.filteredSettings()
		if s.pane != 1 || s.cursor >= len(items) {
			break
		}
		it := items[s.cursor]
		if it.Blocked {
			s.status = "blocked by policy: " + it.Rule + " — never synced"
			break
		}
		path := filepath.Join(m.data.Settings.Config, "settings", filepath.Base(it.App), "exclude.txt")
		return m, func() tea.Msg {
			ex, err := settings.ReadExclusions(path)
			if err == nil {
				id := settings.ExclusionID(it.Source, it.Key)
				ex[id] = !ex[id]
				err = settings.WriteExclusions(path, ex)
			}
			if err == nil && m.data.Sync != nil {
				err = m.data.Sync.AutoSync("exclude")
			}
			return settingsMsg{kind: "done", status: "Exclusion saved", err: err}
		}
	case "c":
		if len(s.apps) == 0 {
			break
		}
		r := s.apps[s.app].recipe
		e := m.data.Settings
		m.confirm = "Capture " + r.Cask + "? y/N"
		m.action = func() tea.Cmd {
			return func() tea.Msg {
				snap, _, err := e.Snapshot(r)
				if err != nil {
					return settingsMsg{err: err}
				}
				dir := filepath.Join(e.Config, "settings", filepath.Base(r.Cask))
				writes, _, err := settings.SnapshotChanges(dir, snap)
				if err == nil {
					err = settings.WriteSnapshot(dir, snap)
				}
				if err == nil && m.data.Sync != nil {
					err = m.data.Sync.AutoSync("capture")
				}
				return settingsMsg{kind: "capture", status: fmt.Sprintf("%d files written", len(writes)), err: err}
			}
		}
	case "d", "R":
		if len(s.apps) == 0 {
			break
		}
		r := s.apps[s.app].recipe
		e := m.data.Settings
		return m, func() tea.Msg {
			if k == "R" && r.QuitFirst {
				running, err := e.Running(r)
				if err != nil {
					return settingsMsg{err: err}
				}
				if running {
					return settingsMsg{status: "quit " + r.Cask + " first"}
				}
			}
			d, err := e.Diff(r)
			kind := "diff"
			if k == "R" {
				kind = "restore-preview"
			}
			return settingsMsg{kind: kind, diff: diffLines(d, k == "R"), err: err}
		}
	}
	return m, nil
}
func settingsRowStyle(it settings.Item, selected bool) lipgloss.Style {
	style := lipgloss.NewStyle()
	if it.Blocked || it.Excluded {
		style = style.Strikethrough(true).Foreground(lipgloss.Color("9"))
	}
	if selected {
		style = style.Background(lipgloss.Color("238")).Bold(true)
	}
	return style
}
func (m Model) viewSettings() string {
	s := m.settings
	var b strings.Builder
	if s.diffOpen {
		h := m.height - 6
		if h < 1 {
			h = 1
		}
		start := s.scroll
		if start >= len(s.diff) {
			start = len(s.diff) - 1
		}
		if start < 0 {
			start = 0
		}
		end := start + h
		if end > len(s.diff) {
			end = len(s.diff)
		}
		for _, line := range s.diff[start:end] {
			fmt.Fprintln(&b, lipgloss.NewStyle().MaxWidth(m.width).Render(line))
		}
		if m.confirm != "" {
			fmt.Fprintln(&b, m.confirm)
		}
		if m.help {
			fmt.Fprintln(&b, "↑↓/j/k move | PgUp/PgDn page | Home/End or g/G top/bottom | Esc/q back | Ctrl+C quit")
		}
		fmt.Fprintln(&b, footer(m.width, "↑↓", "PgUp/PgDn", "g/G Top/Bottom", "? Help", "Esc Back"))
		return b.String()
	}
	var lines []string
	selectedLine := 0
	if s.pane == 0 {
		for _, i := range m.filteredSettingsApps() {
			a := s.apps[i]
			mark := "  "
			if i == s.app {
				mark = "> "
				selectedLine = len(lines)
			}
			snap := ""
			if a.snapshot {
				snap = " ●"
			}
			line := fmt.Sprintf("%s%s (%s)%s", mark, a.recipe.Cask, a.recipe.Status, snap)
			if i == s.app {
				line = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("238")).Render(line)
			}
			lines = append(lines, line)
		}
	} else {
		if len(s.apps) > 0 {
			fmt.Fprintf(&b, "‹ %s  (Esc back)\n", s.apps[s.app].recipe.Cask)
		}
		section := ""
		items := m.filteredSettings()
		for i, it := range items {
			if it.Source != section {
				section = it.Source
				label := section
				if len(s.apps) > 0 {
					for _, loc := range s.apps[s.app].recipe.CustomLocations {
						if section == loc || strings.HasPrefix(section, strings.TrimSuffix(loc, "/")+"/") || (strings.HasPrefix(loc, "~/Library/Preferences/") && section == strings.TrimSuffix(filepath.Base(loc), ".plist")) {
							label += " (custom)"
							break
						}
					}
				}
				lines = append(lines, label)
				for _, w := range s.warnings {
					if strings.HasPrefix(w, section+":") {
						lines = append(lines, "  "+w)
					}
				}
			}
			mark := "  "
			if i == s.cursor {
				mark = "> "
				selectedLine = len(lines)
			}
			lock := ""
			value := it.Display
			if it.Blocked {
				lock = "🔒 "
				value = "[masked]"
			}
			lines = append(lines, settingsRowStyle(it, i == s.cursor).Render(mark+lock+it.Key+"  "+value))
		}
		for _, w := range s.warnings {
			found := false
			for _, it := range items {
				if strings.HasPrefix(w, it.Source+":") {
					found = true
					break
				}
			}
			if !found {
				lines = append(lines, w)
			}
		}
	}
	h := m.height - 8
	if h < 1 {
		h = 1
	}
	start := 0
	if selectedLine >= h {
		start = selectedLine - h + 1
	}
	end := start + h
	if end > len(lines) {
		end = len(lines)
	}
	for _, line := range lines[start:end] {
		fmt.Fprintln(&b, lipgloss.NewStyle().MaxWidth(m.width).Render(line))
	}
	if s.filter != "" || s.filtering {
		fmt.Fprintln(&b, "Filter:", s.filter)
	}
	if s.status != "" {
		fmt.Fprintln(&b, s.status)
	}
	if m.confirm != "" {
		fmt.Fprintln(&b, m.confirm)
	}
	if m.help {
		fmt.Fprintln(&b, "↑↓/j/k move | PgUp/PgDn page | Home/End or g/G top/bottom | / search | Esc clear/back | Enter open | x exclude | c capture | d diff | R restore | r refresh | ←→/Tab tabs | 1–4 tabs | q quit")
	}
	if s.pane == 0 {
		fmt.Fprintln(&b, footer(m.width, "↑↓", "Enter Open", "c Capture", "←→ Tabs", "/ Search", "? Help", "Q Quit"))
	} else {
		fmt.Fprintln(&b, footer(m.width, "↑↓", "x Exclude", "d Diff", "R Restore", "/ Search", "? Help", "Esc Back"))
	}
	return b.String()
}
