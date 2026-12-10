package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/status"
)

// HomeData keeps the home screen independent of disk, Homebrew, and sync details.
type HomeData struct {
	Profiles    func() ([]HomeProfile, string, error)
	Installed   func() ([]manifest.Entry, error)
	ProfileApps func(string) ([]manifest.Entry, error)
	Add, Remove func(string, manifest.Entry) error
	Exe         string
}

type HomeProfile struct{ Name string }

type homeState int

const (
	homeInProfile      homeState = iota // green: installed and in the profile
	homeOutsideProfile                  // yellow: installed and outside the profile
	homeMissing                         // red: in the profile and not installed
)

type homeRow struct {
	entry manifest.Entry
	state homeState
}

func homeSame(a, b manifest.Entry) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Name == b.Name {
		return true
	}
	if a.Kind == "cask" {
		return status.Same(a.Name, b.Name)
	}
	return a.Kind == "brew" && filepath.Base(a.Name) == filepath.Base(b.Name)
}

// homeRows keeps installed apps first and uses the profile's entry for a match,
// so removal preserves full tap names and flags rather than the discovery spelling.
func homeRows(installed, apps []manifest.Entry) []homeRow {
	var rows []homeRow
	matched := make([]bool, len(apps))
	for _, e := range installed {
		if e.Kind == "tap" {
			continue
		}
		r := homeRow{entry: e, state: homeOutsideProfile}
		duplicate := false
		for _, prior := range rows {
			if homeSame(prior.entry, e) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		for i, p := range apps {
			if homeSame(e, p) {
				matched[i] = true
				r.entry, r.state = p, homeInProfile
			}
		}
		rows = append(rows, r)
	}
	for i, e := range apps {
		if !matched[i] && e.Kind != "tap" {
			rows = append(rows, homeRow{entry: e, state: homeMissing})
		}
	}
	return rows
}

func homeRowStyle(state homeState) lipgloss.Style {
	color := "2"
	if state == homeOutsideProfile {
		color = "3"
	}
	if state == homeMissing {
		color = "1"
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color))
}

func homeKey(e manifest.Entry) string { return e.Kind + ":" + e.Name }

// homeCommandArgs returns argv without a shell, keeping names as separate arguments.
func homeCommandArgs(action, profile string, es []manifest.Entry) []string {
	var args []string
	switch action {
	case "i":
		args = []string{"land", "--profile", profile}
	case "r":
		args = []string{"restore"}
	case "u":
		args = []string{"uninstall", "--keep"}
	case "switch":
		return []string{"profile", "use", profile}
	case "s":
		return []string{"sync"}
	default:
		return nil
	}
	if len(es) == 0 {
		return nil
	}
	for _, e := range es {
		args = append(args, e.Name)
	}
	return args
}

type homeLoaded struct {
	profiles  []HomeProfile
	active    string
	installed []manifest.Entry
	apps      map[string][]manifest.Entry
	err       error
}
type homeDone struct{ err error }

// Home is the profile/app comparison shown by plain heron.
type Home struct {
	data                                 HomeData
	profiles                             []HomeProfile
	active                               string
	installed                            []manifest.Entry
	apps                                 map[string][]manifest.Entry
	profile, cursor, pane, width, height int
	marked                               map[string]bool
	busy, help, filtering                bool
	filter, notice, confirm              string
	action                               tea.Cmd
	err                                  error
}

func NewHome(data HomeData) Home {
	return Home{data: data, width: 80, height: 24, marked: map[string]bool{}, busy: true}
}
func (m Home) Init() tea.Cmd { return m.load() }
func (m Home) load() tea.Cmd {
	d := m.data
	return func() tea.Msg {
		r := homeLoaded{active: "default", apps: map[string][]manifest.Entry{}}
		if d.Profiles != nil {
			r.profiles, r.active, r.err = d.Profiles()
			if r.err != nil {
				return r
			}
		}
		if r.active == "" {
			r.active = "default"
		}
		if len(r.profiles) == 0 {
			r.profiles = []HomeProfile{{Name: "default"}}
		}
		if d.Installed != nil {
			r.installed, r.err = d.Installed()
			if r.err != nil {
				return r
			}
		}
		for _, p := range r.profiles {
			if d.ProfileApps != nil {
				r.apps[p.Name], r.err = d.ProfileApps(p.Name)
				if r.err != nil {
					return r
				}
			}
		}
		return r
	}
}
func (m Home) profileName() string {
	if m.profile < len(m.profiles) {
		return m.profiles[m.profile].Name
	}
	return "default"
}
func (m Home) rows() []homeRow {
	var out []homeRow
	for _, r := range homeRows(m.installed, m.apps[m.profileName()]) {
		if strings.Contains(strings.ToLower(manifest.Format(r.entry)), strings.ToLower(m.filter)) {
			out = append(out, r)
		}
	}
	return out
}
func (m Home) current() (homeRow, bool) {
	rows := m.rows()
	if m.cursor < 0 || m.cursor >= len(rows) {
		return homeRow{}, false
	}
	return rows[m.cursor], true
}
func (m Home) pageSize() int { return max(1, m.height-7) }
func (m Home) selected(installed bool) []manifest.Entry {
	var es []manifest.Entry
	// Marks survive filtering, so batch operations act on every marked app.
	for _, r := range homeRows(m.installed, m.apps[m.profileName()]) {
		if (r.state != homeMissing) == installed && r.entry.Kind != "app" && m.marked[homeKey(r.entry)] {
			es = append(es, r.entry)
		}
	}
	if len(es) == 0 {
		if r, ok := m.current(); ok && (r.state != homeMissing) == installed && r.entry.Kind != "app" {
			es = append(es, r.entry)
		}
	}
	return es
}
func (m Home) run(args []string) tea.Cmd {
	if len(args) == 0 {
		return nil
	}
	return tea.ExecProcess(exec.Command(m.data.Exe, args...), func(err error) tea.Msg { return homeDone{err: err} })
}
func (m Home) edit(add bool, e manifest.Entry) tea.Cmd {
	fn, profile := m.data.Remove, m.profileName()
	if add {
		fn = m.data.Add
	}
	return func() tea.Msg {
		if fn == nil {
			return homeDone{err: fmt.Errorf("profile editing is unavailable")}
		}
		return homeDone{err: fn(profile, e)}
	}
}

func (m Home) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case homeLoaded:
		selected := m.profileName()
		first := len(m.profiles) == 0
		m.busy = false
		if v.err != nil {
			m.err = v.err
			return m, nil
		}
		m.profiles, m.active, m.installed, m.apps = v.profiles, v.active, v.installed, v.apps
		m.profile = 0
		if first {
			selected = m.active
		}
		for i, p := range m.profiles {
			if p.Name == selected {
				m.profile = i
			}
		}
		m.cursor = moveCursor(m.cursor, len(m.rows()), m.pageSize(), "")
	case homeDone:
		m.err = v.err
		m.marked = map[string]bool{}
		m.busy = true
		return m, m.load()
	case tea.KeyMsg:
		k := v.String()
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		if m.confirm != "" {
			action := m.action
			m.confirm, m.action = "", nil
			if k == "y" || k == "Y" {
				m.busy = true
				return m, action
			}
			return m, nil
		}
		if m.help {
			if k == "?" || k == "q" || k == "esc" {
				m.help = false
			}
			return m, nil
		}
		if m.filtering {
			switch k {
			case "esc":
				m.filter, m.filtering = "", false
			case "enter":
				m.filtering = false
			case "backspace":
				r := []rune(m.filter)
				if len(r) > 0 {
					m.filter = string(r[:len(r)-1])
				}
			default:
				m.filter += string(v.Runes)
			}
			m.cursor = 0
			return m, nil
		}
		switch k {
		case "q", "esc":
			return m, tea.Quit
		case "?":
			m.help = true
			return m, nil
		}
		if m.busy {
			return m, nil
		}
		m.notice, m.err = "", nil
		switch k {
		case "tab", "shift+tab", "left", "right":
			m.pane = 1 - m.pane
		case "/":
			m.filtering = true
			m.pane = 1
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
			if m.pane == 0 {
				previous := m.profile
				m.profile = moveCursor(m.profile, len(m.profiles), m.pageSize(), k)
				if previous != m.profile {
					m.cursor = 0
					m.marked = map[string]bool{}
				}
			} else {
				m.cursor = moveCursor(m.cursor, len(m.rows()), m.pageSize(), k)
			}
		case "enter":
			if m.pane == 0 && m.profileName() != m.active {
				m.confirm = "Switch this Mac to profile " + m.profileName() + "? y/N"
				m.action = m.run(homeCommandArgs("switch", m.profileName(), nil))
			}
		case "s":
			m.busy = true
			return m, m.run(homeCommandArgs("s", "", nil))
		default:
			if m.pane != 1 {
				return m, nil
			}
			switch k {
			case "m":
				if r, ok := m.current(); ok {
					m.marked[homeKey(r.entry)] = !m.marked[homeKey(r.entry)]
				}
			case " ":
				if r, ok := m.current(); ok {
					switch r.state {
					case homeMissing:
						m.marked[homeKey(r.entry)] = !m.marked[homeKey(r.entry)]
					case homeOutsideProfile:
						if r.entry.Kind == "app" {
							m.notice = "Add an App Store ID or a matching cask with heron catch."
							break
						}
						m.busy = true
						return m, m.edit(true, r.entry)
					case homeInProfile:
						m.confirm = "Remove " + r.entry.Name + " from profile " + m.profileName() + "? y/N"
						m.action = m.edit(false, r.entry)
					}
				}
			case "i", "r", "u":
				es := m.selected(k != "i")
				args := homeCommandArgs(k, m.profileName(), es)
				if len(args) == 0 {
					break
				}
				if k == "u" {
					m.confirm = fmt.Sprintf("Uninstall %d app(s) from this Mac? y/N", len(es))
					m.action = m.run(args)
				} else {
					m.busy = true
					return m, m.run(args)
				}
			}
		}
	}
	return m, nil
}

func (m Home) View() string {
	width := max(1, m.width)
	fit := func(s string, w int) string { return ansi.Truncate(s, max(1, w), "…") }
	title := lipgloss.NewStyle().Bold(true)
	if m.help {
		lines := []string{
			"heron — profiles and apps", "",
			"↑↓ / j/k: move; PgUp/PgDn: page; Home/End: top/bottom",
			"Tab / ← / →: switch panes; Enter: switch this Mac's profile",
			"Space: add yellow / remove green / mark red for install",
			"m: mark/unmark an app for batch install, restore or uninstall",
			"i: install marked red apps, or the highlighted red app",
			"r: restore settings for marked/highlighted installed apps",
			"u: uninstall marked/highlighted installed apps (asks y/N)",
			"s: sync; /: filter apps; Enter: finish filter; Esc: cancel filter",
			"?: close help; q / Esc / Ctrl+C: quit", "",
			"Green [x]: in profile; yellow [ ]: outside; red [ ]: not installed",
		}
		for i := range lines {
			lines[i] = fit(lines[i], width)
		}
		return strings.Join(lines, "\n") + "\n"
	}
	left := min(20, max(8, width/4))
	right := max(1, width-left-3)
	rows := m.rows()
	var b strings.Builder
	fmt.Fprintln(&b, title.Render(fit("heron · This Mac: "+m.active, width)))
	lh, rh := "Profiles", "Apps · "+m.profileName()
	if m.pane == 0 {
		lh = "> " + lh
	} else {
		rh = "> " + rh
	}
	fmt.Fprintln(&b, title.Render(fit(lh, left))+strings.Repeat(" ", max(0, left-lipgloss.Width(fit(lh, left))))+" │ "+title.Render(fit(rh, right)))
	h := m.pageSize()
	ps, rs := max(0, m.profile-h+1), max(0, m.cursor-h+1)
	for n := 0; n < h; n++ {
		l, r := "", ""
		if i := ps + n; i < len(m.profiles) {
			p := m.profiles[i]
			// Cursor and active-profile dot get their own columns, like "> [x]" on the right.
			cursor, dot := "  ", "  "
			if i == m.profile {
				cursor = "> "
			}
			if p.Name == m.active {
				dot = "● "
			}
			l = fit(cursor+dot+p.Name, left)
			if p.Name == m.active {
				l = homeRowStyle(homeInProfile).Bold(true).Render(l)
			}
			if i == m.profile && m.pane == 0 {
				l = title.Render(l)
			}
		}
		if i := rs + n; i < len(rows) {
			row := rows[i]
			check := "[ ]"
			if row.state == homeInProfile {
				check = "[x]"
			}
			marked := m.marked[homeKey(row.entry)]
			if row.state == homeMissing && marked {
				check = "[+]"
			}
			prefix := "  "
			if i == m.cursor {
				prefix = "> "
			}
			text := manifest.Format(row.entry)
			if row.entry.Kind == "app" {
				text = filepath.Base(row.entry.Name) + " (" + row.entry.AppName + ")"
			}
			if marked && row.state != homeMissing {
				text += " *"
			}
			r = homeRowStyle(row.state).Bold(i == m.cursor && m.pane == 1).Render(fit(prefix+check+" "+text, right))
		} else if n == 0 && len(rows) == 0 {
			r = "No apps"
		}
		fmt.Fprintln(&b, l+strings.Repeat(" ", max(0, left-lipgloss.Width(l)))+" │ "+r)
	}
	legend := homeRowStyle(homeInProfile).Render("green = in profile") + " · " + homeRowStyle(homeOutsideProfile).Render("yellow = not in profile") + " · " + homeRowStyle(homeMissing).Render("red = not installed")
	fmt.Fprintln(&b, fit(legend, width))
	message := m.notice
	if m.busy {
		message = "Loading…"
	}
	if m.filter != "" || m.filtering {
		message = "/" + m.filter
	}
	if m.err != nil {
		message = "Error: " + m.err.Error()
	}
	if m.confirm != "" {
		message = m.confirm
	}
	fmt.Fprintln(&b, fit(message, width))
	fmt.Fprintln(&b, footer(width, "↑↓ Tab", "Space Edit", "m Mark", "i/r/u", "s Sync", "/ Filter", "? Help", "q Quit"))
	return b.String()
}
