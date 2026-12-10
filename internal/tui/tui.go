package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"github.com/themarinafoundry/heron/internal/settings"
	"github.com/themarinafoundry/heron/internal/status"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type Data struct {
	Settings             *settings.Engine
	Sync                 *syncengine.Engine
	Scheduler            *syncengine.Scheduler
	Entries              []manifest.Entry
	Load                 func() ([]scan.App, error)
	Runner               brew.Runner
	Bin, State, Manifest string
	Reload               func() ([]manifest.Entry, error)
}
type result struct {
	apps     []scan.App
	entries  []manifest.Entry
	items    []status.Item
	drift    []manifest.Entry
	services map[string]bool
	skipped  map[string]bool
	trust    brew.Trust
	err      error
}
type row struct {
	text, detail, state, section string
	entry                        manifest.Entry
	app                          *scan.App
	strike                       bool
}
type tabModel interface {
	rows(*Model) []row
	footer() string
}
type homeTab struct{}
type outsideTab struct{}
type placeholderTab struct{}

func (homeTab) footer() string {
	return "i install selected • u uninstall • a add drift • t trust tap"
}
func (outsideTab) footer() string        { return "enter adopt • f reinstall • s skip • a add cask" }
func (placeholderTab) footer() string    { return "" }
func (placeholderTab) rows(*Model) []row { return []row{{text: "This tab arrives in the next phase."}} }
func (homeTab) rows(m *Model) []row {
	var rows []row
	for _, i := range m.items {
		section := "Entries in heron.txt"
		if i.Kind == "tap" {
			section = "Taps"
		}
		state := i.Status
		// brew services reports short names (mongodb-community, not mongodb/brew/mongodb-community).
		if i.Kind == "brew" && m.services[filepath.Base(i.Name)] {
			state += ", service running"
		}
		rows = append(rows, row{text: manifest.Format(i.Entry) + "  " + state, detail: i.Prediction, state: i.Status, section: section, entry: i.Entry})
	}
	for _, e := range m.drift {
		rows = append(rows, row{text: manifest.Format(e) + "  drift", section: "On this Mac but not in heron.txt", entry: e, state: "drift"})
	}
	return rows
}
func (outsideTab) rows(m *Model) []row {
	var rows []row
	for i := range m.apps {
		a := &m.apps[i]
		token, version := "—", "—"
		if a.Cask != nil {
			token = a.Cask.Token
			version = a.Cask.Version
		}
		state := a.Prediction
		if m.skipped[a.Path] {
			state = "skipped"
		}
		rows = append(rows, row{text: fmt.Sprintf("%s  %s  %s  %s  %s", filepath.Base(a.Path), token, a.ShortVersion, version, state), state: state, app: a, detail: "auto_updates skips Homebrew's version check; otherwise bundle versions must match. brew --dry-run does not test adoption. After adoption, brew uninstall deletes the app."})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].state != "skipped" && rows[j].state == "skipped" })
	return rows
}

type Model struct {
	settings                   settingsModel
	sync                       syncModel
	data                       Data
	tabs                       []tabModel
	tab, cursor, width, height int
	apps                       []scan.App
	items                      []status.Item
	drift                      []manifest.Entry
	services, skipped          map[string]bool
	selected                   map[string]bool
	trust                      brew.Trust
	err                        error
	help, filtering            bool
	filter, confirm            string
	notice                     string
	action                     func() tea.Cmd
}

func New(d Data) Model {
	return Model{data: d, tabs: []tabModel{homeTab{}, outsideTab{}, placeholderTab{}, placeholderTab{}}, width: 80, height: 24, selected: map[string]bool{}}
}
func (m Model) load() tea.Cmd {
	d := m.data
	return func() tea.Msg {
		r := result{}
		if d.Reload != nil {
			r.entries, r.err = d.Reload()
			if r.err != nil {
				return r
			}
		} else {
			r.entries = d.Entries
		}
		if d.Load != nil {
			r.apps, r.err = d.Load()
			if r.err != nil {
				return r
			}
		}
		r.skipped, r.err = config.Lines(filepath.Join(d.State, "skipped-apps"))
		if r.err != nil {
			return r
		}
		if d.Runner != nil && d.Bin != "" {
			r.trust = brew.LoadTrust(d.Runner, d.Bin)
			r.items, r.err = status.Plan(d.Runner, d.Bin, r.entries, r.trust, r.apps)
			if r.err != nil {
				return r
			}
			r.drift, r.err = status.Drift(d.Runner, d.Bin, r.entries)
			if r.err != nil {
				return r
			}
			r.services = map[string]bool{}
			b, e := d.Runner.Run(d.Bin, "services", "list", "--json")
			if e == nil {
				parseServices(b, r.services)
			}
		} else {
			for _, e := range r.entries {
				r.items = append(r.items, status.Item{Entry: e, Status: "unknown"})
			}
		}
		return r
	}
}
func (m Model) Init() tea.Cmd { return m.load() }
func (m Model) rows() []row {
	var out []row
	for _, r := range m.tabs[m.tab].rows(&m) {
		if m.filter == "" || strings.Contains(strings.ToLower(r.text), strings.ToLower(m.filter)) {
			out = append(out, r)
		}
	}
	return out
}
func (m Model) current() (row, bool) {
	rows := m.rows()
	if m.cursor >= len(rows) {
		return row{}, false
	}
	return rows[m.cursor], true
}
func key(r row) string {
	if r.app != nil {
		return r.app.Path
	}
	return r.entry.Kind + ":" + r.entry.Name
}
func (m Model) run(args ...string) tea.Cmd {
	c := exec.Command(m.data.Bin, args...)
	c.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
	return tea.ExecProcess(c, func(err error) tea.Msg { return completed{err: err} })
}

type completed struct {
	err   error
	trust string
}

// uninstallCommands keeps every argument separate, including names from the manifest.
func uninstallCommands(bin string, es []manifest.Entry) ([][]string, []string) {
	var commands [][]string
	var skipped []string
	for _, e := range es {
		switch e.Kind {
		case "cask":
			commands = append(commands, []string{bin, "uninstall", "--cask", e.Name})
		case "brew":
			if e.Service {
				commands = append(commands, []string{bin, "services", "stop", e.Name})
			}
			commands = append(commands, []string{bin, "uninstall", "--formula", e.Name})
		case "tap":
			commands = append(commands, []string{bin, "untap", e.Name})
		default:
			skipped = append(skipped, e.Kind+" "+e.Name)
		}
	}
	return commands, skipped
}

type uninstallCompleted struct {
	remaining     [][]string
	err           error
	ignoreFailure bool
}

func runUninstall(commands [][]string) tea.Cmd {
	argv := commands[0]
	c := exec.Command(argv[0], argv[1:]...)
	c.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
	return tea.ExecProcess(c, func(err error) tea.Msg {
		// A stopped or unavailable service must not prevent uninstalling its formula.
		return uninstallCompleted{remaining: commands[1:], err: err, ignoreFailure: argv[1] == "services"}
	})
}

func uninstallableRow(r row) bool {
	return r.section == "Entries in heron.txt" && r.state == "installed" ||
		r.section == "Taps" && (r.state == "installed" || r.state == "trusted")
}

// withTaps puts the tap lines that the chosen formulae and casks come from first,
// so brew bundle taps them (with their trust flag) before installing.
func withTaps(es, all []manifest.Entry) []manifest.Entry {
	if len(es) == 0 {
		return es
	}
	need := map[string]bool{}
	for _, e := range es {
		if t := brew.TapOf(e.Name); t != "" {
			need[strings.ToLower(t)] = true
		}
	}
	var out []manifest.Entry
	for _, e := range all {
		if e.Kind == "tap" && need[strings.ToLower(e.Name)] {
			out = append(out, e)
			delete(need, strings.ToLower(e.Name))
		}
	}
	for _, e := range es {
		if e.Kind != "tap" {
			out = append(out, e)
		}
	}
	return out
}

func persist(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	_, e = fmt.Fprintln(f, line)
	return e
}
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case syncMsg:
		return m.updateSyncMsg(v)
	case settingsMsg:
		return m.updateSettingsMsg(v)
	case result:
		m.apps, m.items, m.drift, m.services, m.skipped, m.trust, m.err = v.apps, v.items, v.drift, v.services, v.skipped, v.trust, v.err
		m.data.Entries = v.entries
	case completed:
		m.err = v.err
		if v.err != nil {
			return m, nil
		}
		return m, m.load()
	case uninstallCompleted:
		if v.ignoreFailure {
			v.err = nil
		}
		if v.err == nil && len(v.remaining) > 0 {
			return m, runUninstall(v.remaining)
		}
		m.selected = map[string]bool{}
		m.err = v.err
		if v.err == nil {
			m.notice = strings.TrimSpace("Uninstalled. They stay in heron.txt; remove with heron release <name>. " + m.notice)
		}
		load := m.load()
		return m, func() tea.Msg {
			r := load().(result)
			if r.err == nil {
				r.err = v.err
			}
			return r
		}
	case tea.KeyMsg:
		k := v.String()
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		if m.confirm != "" {
			if k == "y" {
				action := m.action
				m.confirm, m.action = "", nil
				if m.tab == 3 {
					m.sync.busy = true
					m.sync.status = "Working…"
				}
				if action != nil {
					return m, action()
				}
				return m, nil
			}
			m.confirm, m.action = "", nil
			return m, nil
		}
		if m.help {
			if k == "?" || k == "esc" || k == "q" {
				m.help = false
			}
			return m, nil
		}
		if k == "?" && !m.filtering && !(m.tab == 2 && m.settings.filtering) {
			m.help = true
			return m, nil
		}
		if m.tab == 2 && (m.settings.filtering || m.settings.diffOpen || m.settings.pane == 1 || ((k == "esc" || k == "q") && m.settings.filter != "")) {
			return m.updateSettingsKey(v)
		}
		if m.filtering {
			switch k {
			case "esc":
				m.filter = ""
				m.filtering = false
			case "enter":
				m.filtering = false
			case "backspace":
				if len(m.filter) > 0 {
					m.filter = m.filter[:len(m.filter)-1]
				}
			default:
				if len(v.Runes) > 0 {
					m.filter += string(v.Runes)
				}
			}
			m.cursor = 0
			if m.tab == 3 {
				m.sync.scroll = 0
			}
			return m, nil
		}
		if (k == "esc" || k == "q") && m.filter != "" {
			m.filter = ""
			m.cursor = 0
			return m, nil
		}
		if k == "?" {
			m.help = true
			return m, nil
		}
		if k == "right" || k == "left" || k == "tab" || k == "shift+tab" || k == "1" || k == "2" || k == "3" || k == "4" {
			switch k {
			case "right", "tab":
				m.tab = (m.tab + 1) % 4
			case "left", "shift+tab":
				m.tab = (m.tab + 3) % 4
			default:
				m.tab = int(k[0] - '1')
			}
			m.cursor = 0
			m.filter = ""
			m.filtering = false
			if m.tab == 2 {
				return m, m.loadSettings()
			}
			if m.tab == 3 {
				return m, m.loadSync()
			}
			return m, nil
		}
		if m.tab == 2 {
			return m.updateSettingsKey(v)
		}
		if m.tab == 3 {
			if k == "q" {
				return m, tea.Quit
			}
			return m.updateSyncKey(k)
		}
		switch k {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
			m.cursor = moveCursor(m.cursor, len(m.rows()), m.pageSize(), k)
		case "/":
			m.filtering = true
		case "esc":
			m.filter = ""
			m.cursor = 0
		case "?":
			m.help = !m.help
		case "r":
			return m, m.load()
		case " ":
			if r, ok := m.current(); ok {
				m.selected[key(r)] = !m.selected[key(r)]
			}
		case "s":
			if r, ok := m.current(); ok && m.tab == 1 && r.app != nil && !m.skipped[r.app.Path] {
				m.err = persist(filepath.Join(m.data.State, "skipped-apps"), r.app.Path)
				return m, m.load()
			}
		case "a":
			if r, ok := m.current(); ok {
				e := r.entry
				if m.tab == 1 && r.app != nil && r.app.Cask != nil {
					e = manifest.Entry{Kind: "cask", Name: r.app.Cask.Token}
				} else if m.tab != 0 || r.section != "On this Mac but not in heron.txt" {
					break
				}
				path, syncer := m.data.Manifest, m.data.Sync
				return m, func() tea.Msg {
					err := manifest.Add(path, e)
					if err == nil && syncer != nil {
						err = syncer.AutoSync("add")
					}
					return completed{err: err}
				}
			}
		case "t":
			if r, ok := m.current(); ok && m.tab == 0 && r.entry.Kind == "tap" && r.state == "needs trust" {
				name := r.entry.Name
				m.confirm = "Trust tap " + name + "? y/N"
				// Homebrew records the trust itself; the next load reads it back.
				m.action = func() tea.Cmd { return m.run("trust", "--tap", name) }
			}
		case "enter", "f":
			if r, ok := m.current(); ok && m.tab == 1 && r.app != nil && r.app.Cask != nil {
				token := r.app.Cask.Token
				flag := "--adopt"
				m.confirm = "Adopt " + filepath.Base(r.app.Path) + " with cask " + token + "? y/N"
				if !strings.HasPrefix(r.app.Prediction, "adopt OK") && !strings.HasPrefix(r.app.Prediction, "likely OK") {
					m.confirm = "Prediction: " + r.app.Prediction + ", so adoption will probably fail. Adopt " + filepath.Base(r.app.Path) + " anyway? y/N"
				}
				if k == "f" {
					flag = "--force"
					m.confirm = "Replace " + filepath.Base(r.app.Path) + " (~/Library preferences kept)? y/N"
				}
				m.action = func() tea.Cmd { return m.run("install", "--cask", flag, token) }
			}
		case "i":
			if m.tab == 0 {
				var es []manifest.Entry
				for _, r := range m.rows() {
					if r.section == "Entries in heron.txt" && r.state == "missing" && m.selected[key(r)] {
						es = append(es, r.entry)
					}
				}
				// Nothing selected: act on the highlighted row.
				if r, ok := m.current(); ok && len(es) == 0 && r.section == "Entries in heron.txt" && r.state == "missing" {
					es = append(es, r.entry)
				}
				es = withTaps(es, m.data.Entries)
				trust := m.trust
				if len(es) > 0 {
					m.confirm = fmt.Sprintf("Install %d selected entries? y/N", len(es))
					m.action = func() tea.Cmd {
						f, e := os.CreateTemp("", "heron-Brewfile-*")
						if e != nil {
							return func() tea.Msg { return completed{err: e} }
						}
						name := f.Name()
						_, e = f.WriteString(brew.Brewfile(es, trust))
						if closeErr := f.Close(); e == nil {
							e = closeErr
						}
						if e != nil {
							os.Remove(name)
							return func() tea.Msg { return completed{err: e} }
						}
						c := exec.Command(m.data.Bin, "bundle", "install", "--verbose", "--file="+name, "--no-upgrade")
						c.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1")
						return tea.ExecProcess(c, func(err error) tea.Msg { os.Remove(name); return completed{err: err} })
					}
				}
			}
		case "u":
			if m.tab == 0 {
				m.notice = ""
				var es []manifest.Entry
				for _, r := range (homeTab{}).rows(&m) {
					if uninstallableRow(r) && m.selected[key(r)] {
						es = append(es, r.entry)
					}
				}
				if r, ok := m.current(); ok && len(es) == 0 && uninstallableRow(r) {
					es = append(es, r.entry)
				}
				commands, skipped := uninstallCommands(m.data.Bin, es)
				if len(skipped) > 0 {
					m.notice = "Skipped unsupported kinds: " + strings.Join(skipped, ", ")
				}
				if len(commands) == 0 {
					m.notice = strings.TrimSpace("Select installed apps with Space, then press u. " + m.notice)
					return m, nil
				}
				var names []string
				for _, argv := range commands {
					if argv[1] != "services" {
						names = append(names, argv[len(argv)-1])
					}
				}
				m.confirm = "Uninstall " + strings.Join(names, ", ") + "? y/N"
				m.action = func() tea.Cmd { return runUninstall(commands) }
			}
		}
	}
	return m, nil
}
func (m Model) View() string {
	tabs := []string{"1 Homebrew", "2 Outside Homebrew", "3 Settings", "4 Sync"}
	color := os.Getenv("NO_COLOR") == ""
	if color {
		tabs[m.tab] = lipgloss.NewStyle().Bold(true).Background(lipgloss.Color("62")).Render(tabs[m.tab])
	} else {
		tabs[m.tab] = "[" + tabs[m.tab] + "]"
	}
	var b strings.Builder
	fmt.Fprintln(&b, strings.Join(tabs, "  "))
	if m.err != nil {
		fmt.Fprintln(&b, "Error:", m.err)
	}
	if m.filter != "" || m.filtering {
		fmt.Fprintln(&b, "Filter:", m.filter)
	}
	if m.tab == 2 {
		return b.String() + m.viewSettings()
	}
	if m.tab == 3 {
		return b.String() + m.viewSync()
	}
	rows := m.rows()
	height := m.height - 11
	if height < 1 {
		height = 1
	}
	start := 0
	if m.cursor >= height {
		start = m.cursor - height + 1
	}
	end := start + height
	if end > len(rows) {
		end = len(rows)
	}
	section := ""
	for i := start; i < end; i++ {
		r := rows[i]
		if r.section != "" && r.section != section {
			fmt.Fprintln(&b, r.section)
			section = r.section
		}
		mark := "  "
		if i == m.cursor {
			mark = "> "
		}
		check := "[ ] "
		if m.selected[key(r)] {
			check = "[x] "
		}
		line := mark + check + r.text
		if color {
			style := lipgloss.NewStyle()
			switch {
			case strings.Contains(r.state, "installed"), strings.Contains(r.state, "OK"), r.state == "trusted":
				style = style.Foreground(lipgloss.Color("2"))
			case strings.Contains(r.state, "missing"), strings.Contains(r.state, "trust"):
				style = style.Foreground(lipgloss.Color("3"))
			case strings.Contains(r.state, "mismatch"), strings.Contains(r.state, "blocked"):
				style = style.Foreground(lipgloss.Color("1"))
			case r.state == "skipped":
				style = style.Foreground(lipgloss.Color("8"))
			}
			if r.strike {
				style = style.Strikethrough(true)
			}
			if i == m.cursor {
				style = style.Background(lipgloss.Color("238")).Bold(true)
			}
			line = style.Render(line)
		}
		if m.width > 0 {
			line = lipgloss.NewStyle().MaxWidth(m.width).Render(line)
		}
		fmt.Fprintln(&b, line)
	}
	if r, ok := m.current(); ok && r.detail != "" {
		fmt.Fprintln(&b, "\nDetails:", r.detail)
	}
	if m.notice != "" {
		fmt.Fprintln(&b, "\n"+m.notice)
	}
	if m.confirm != "" {
		fmt.Fprintln(&b, "\n"+m.confirm)
	}
	if m.help {
		fmt.Fprintln(&b, "↑↓/j/k move | PgUp/PgDn page | Home/End or g/G top/bottom | ←→/Tab tabs | 1–4 tabs | Space select | / search | Esc clear | r refresh | i install | u uninstall | a add | t trust | Enter adopt | f reinstall | s skip | q quit")
	}
	if m.tab == 0 {
		fmt.Fprintln(&b, footer(m.width, "↑↓ Move", "Space Select", "i Install", "u Uninstall", "←→ Tabs", "/ Search", "? Help", "q Quit"))
	} else {
		fmt.Fprintln(&b, footer(m.width, "↑↓ Move", "Enter Adopt", "a Add", "←→ Tabs", "/ Search", "? Help", "q Quit"))
	}
	return b.String()
}

func (m Model) pageSize() int {
	h := m.height - 11
	if h < 1 {
		return 1
	}
	return h
}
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
