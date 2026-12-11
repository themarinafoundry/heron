package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/status"
)

// HomeData keeps heron scout independent of disk, Homebrew, and Git details.
type HomeData struct {
	Profiles    func() ([]HomeProfile, string, error)
	Installed   func() ([]manifest.Entry, error)
	ProfileApps func(string) ([]manifest.Entry, error)
	// Differs compares this Mac's settings with a profile's, by settings id (the app name
	// in lower case, such as zsh or ghostty): the lines that differ, + only on this Mac.
	Differs func(string) (map[string][]string, error)
	// Add puts an app in a profile with this Mac's settings; Update saves this Mac's
	// settings into the profile; Remove takes an app and its settings out.
	Add, Update, Remove func(string, manifest.Entry) error
	// Sync records the edits in the profile files, without pushing; heron calls it once,
	// on quit.
	Sync func() error
}

// SettingsID is the settings name of an entry: zsh, ghostty, orca for stablyai/orca/orca.
func SettingsID(e manifest.Entry) string { return strings.ToLower(filepath.Base(e.Name)) }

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

// homeStep is one stage of loading, shown with a spinner as "(2/3)".
type homeStep struct {
	label string
	run   func(*homeLoaded) error
}

type homeLoaded struct {
	profiles  []HomeProfile
	active    string
	installed []manifest.Entry
	apps      map[string][]manifest.Entry
	differs   map[string]map[string][]string
}

// homeProgress reports that step n of the load finished (or failed).
type homeProgress struct {
	n    int
	data homeLoaded
	err  error
}

// homePending is a change marked with Space, applied only when the user saves on quit.
type homePending struct {
	profile     string
	entry       manifest.Entry
	add, update bool
}

// homeApplied reports that pending change n was written (or failed).
type homeApplied struct {
	n   int
	err error
}

// homeSaved is the result of recording the saved changes on this Mac.
type homeSaved struct{ err error }

// Home is the profile/app comparison shown by plain heron.
type Home struct {
	data                                 HomeData
	profiles                             []HomeProfile
	active                               string
	installed                            []manifest.Entry
	apps                                 map[string][]manifest.Entry
	differs                              map[string]map[string][]string // profile → settings id → lines
	detail                               bool                           // Enter shows the settings differences
	profile, cursor, pane, width, height int
	steps                                []homeStep
	step                                 int // index of the running load step; len(steps) when done
	partial                              homeLoaded
	busy                                 string // what is running, shown next to the spinner
	started                              time.Time
	spin                                 spinner.Model
	pending                              map[string]homePending // marked with Space, not yet saved
	order                                []string               // pending keys in the order marked
	saving                               []homePending          // being written on quit
	asking, saveFailed                   bool                   // asking = "Save changes?" is shown
	saved                                int                    // changes saved on quit
	notice                               string
	err                                  error
}

func NewHome(data HomeData) Home {
	m := Home{data: data, width: 80, height: 24, pending: map[string]homePending{}, spin: newLoader(), started: time.Now()}
	m.steps = []homeStep{
		{"Reading profiles", func(r *homeLoaded) error {
			r.active = "default"
			if data.Profiles != nil {
				var err error
				if r.profiles, r.active, err = data.Profiles(); err != nil {
					return err
				}
			}
			if r.active == "" {
				r.active = "default"
			}
			if len(r.profiles) == 0 {
				r.profiles = []HomeProfile{{Name: "default"}}
			}
			return nil
		}},
		{"Looking at Homebrew and /Applications", func(r *homeLoaded) error {
			if data.Installed == nil {
				return nil
			}
			var err error
			r.installed, err = data.Installed()
			return err
		}},
		{"Reading each profile's apps", func(r *homeLoaded) error {
			r.apps = map[string][]manifest.Entry{}
			for _, p := range r.profiles {
				if data.ProfileApps == nil {
					continue
				}
				apps, err := data.ProfileApps(p.Name)
				if err != nil {
					return err
				}
				r.apps[p.Name] = apps
			}
			return nil
		}},
		{"Comparing settings with this Mac", func(r *homeLoaded) error {
			r.differs = map[string]map[string][]string{}
			for _, p := range r.profiles {
				if data.Differs == nil {
					continue
				}
				d, err := data.Differs(p.Name)
				if err != nil {
					return err
				}
				r.differs[p.Name] = d
			}
			return nil
		}},
	}
	m.busy = m.steps[0].label
	return m
}

func (m Home) Init() tea.Cmd { return tea.Batch(m.spin.Tick, m.runStep(0, homeLoaded{})) }

func (m Home) runStep(n int, r homeLoaded) tea.Cmd {
	step := m.steps[n]
	return func() tea.Msg {
		err := step.run(&r)
		return homeProgress{n: n, data: r, err: err}
	}
}

// load runs every step at once; tests use it to get a loaded model in one message.
func (m Home) load() tea.Cmd {
	steps := m.steps
	return func() tea.Msg {
		var r homeLoaded
		for i, s := range steps {
			if err := s.run(&r); err != nil {
				return homeProgress{n: i, data: r, err: err}
			}
		}
		return homeProgress{n: len(steps) - 1, data: r}
	}
}

func (m Home) profileName() string {
	if m.profile < len(m.profiles) {
		return m.profiles[m.profile].Name
	}
	return "default"
}
func (m Home) rows() []homeRow { return homeRows(m.installed, m.apps[m.profileName()]) }
func (m Home) current() (homeRow, bool) {
	rows := m.rows()
	if m.cursor < 0 || m.cursor >= len(rows) {
		return homeRow{}, false
	}
	return rows[m.cursor], true
}
func (m Home) pageSize() int { return max(1, m.height-7) }

// differ returns the settings lines that differ between this Mac and the profile for a row
// that is installed and in the profile.
func (m Home) differ(r homeRow) []string {
	if r.state != homeInProfile {
		return nil
	}
	return m.differs[m.profileName()][SettingsID(r.entry)]
}

func (m Home) pendingKey(profile string, e manifest.Entry) string {
	return profile + "|" + homeKey(e)
}

// toggle marks or unmarks a change for the highlighted app; nothing is written yet.
// update marks saving this Mac's settings into the profile instead of adding or removing.
func (m *Home) toggle(r homeRow, update bool) {
	if r.state == homeOutsideProfile && r.entry.Kind == "app" {
		m.notice = "heron can't add this app: no Homebrew cask matches it."
		return
	}
	k := m.pendingKey(m.profileName(), r.entry)
	if _, ok := m.pending[k]; !ok && update && len(m.differ(r)) == 0 {
		m.notice = "This Mac's settings for " + SettingsID(r.entry) + " already match the profile."
		return
	}
	if _, ok := m.pending[k]; ok {
		delete(m.pending, k)
		for i, o := range m.order {
			if o == k {
				m.order = append(m.order[:i], m.order[i+1:]...)
				break
			}
		}
	} else {
		m.pending[k] = homePending{profile: m.profileName(), entry: r.entry, add: !update && r.state == homeOutsideProfile, update: update}
		m.order = append(m.order, k)
	}
	m.notice = ""
	if n := len(m.pending); n > 0 {
		m.notice = fmt.Sprintf("%d change(s) marked. q asks whether to save them.", n)
	}
}

// apply writes pending change n; Update chains them, then syncs.
func (m Home) apply(n int) tea.Cmd {
	p := m.saving[n]
	fn := m.data.Remove
	if p.add {
		fn = m.data.Add
	}
	if p.update {
		fn = m.data.Update
	}
	return func() tea.Msg {
		if fn == nil {
			return homeApplied{n: n, err: fmt.Errorf("profile editing is unavailable")}
		}
		if err := fn(p.profile, p.entry); err != nil {
			return homeApplied{n: n, err: fmt.Errorf("%s %s: %w", p.profile, p.entry.Name, err)}
		}
		return homeApplied{n: n}
	}
}

func (m Home) save() (Home, tea.Cmd) {
	m.asking = false
	m.saving = nil
	for _, k := range m.order {
		m.saving = append(m.saving, m.pending[k])
	}
	m.started = time.Now()
	m.busy = fmt.Sprintf("Saving 1/%d", len(m.saving))
	return m, tea.Batch(m.spin.Tick, m.apply(0))
}

func (m Home) sync() tea.Cmd {
	sync := m.data.Sync
	return func() tea.Msg {
		if sync == nil {
			return homeSaved{}
		}
		return homeSaved{err: sync()}
	}
}

func (m Home) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case spinner.TickMsg:
		if m.busy == "" {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(v)
		return m, cmd
	case homeProgress:
		if v.err != nil {
			m.busy, m.err = "", v.err
			return m, nil
		}
		m.partial = v.data
		if v.n+1 < len(m.steps) {
			m.step = v.n + 1
			m.busy = m.steps[m.step].label
			return m, m.runStep(m.step, v.data)
		}
		m.step, m.busy = len(m.steps), ""
		m.profiles, m.active, m.installed, m.apps, m.differs = v.data.profiles, v.data.active, v.data.installed, v.data.apps, v.data.differs
		m.profile = 0
		for i, p := range m.profiles {
			if p.Name == m.active {
				m.profile = i
			}
		}
		m.cursor = moveCursor(m.cursor, len(m.rows()), m.pageSize(), "")
	case homeApplied:
		if v.err != nil {
			m.busy, m.err, m.saveFailed = "", v.err, true
			m.notice = "Some changes were not saved. Press q to quit."
			return m, nil
		}
		if v.n+1 < len(m.saving) {
			m.busy = fmt.Sprintf("Saving %d/%d", v.n+2, len(m.saving))
			return m, m.apply(v.n + 1)
		}
		m.busy = "Saving"
		return m, m.sync()
	case homeSaved:
		m.busy = ""
		if v.err != nil {
			m.saveFailed, m.err = true, v.err
			m.notice = "Saved in the profile files but not recorded. q quits."
			return m, nil
		}
		m.saved = len(m.saving)
		return m, tea.Quit
	case tea.KeyMsg:
		k := v.String()
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		if m.busy != "" {
			return m, nil
		}
		if m.asking {
			switch k {
			case "y", "Y":
				return m.save()
			case "n", "N":
				return m, tea.Quit
			default:
				m.asking = false
			}
			return m, nil
		}
		m.err = nil
		if m.detail {
			switch k {
			case "u":
				if r, ok := m.current(); ok {
					m.toggle(r, true)
				}
				m.detail = false
			case "q", "esc", "enter":
				m.detail = false
			}
			return m, nil
		}
		switch k {
		case "q", "esc":
			if len(m.pending) == 0 || m.saveFailed {
				return m, tea.Quit
			}
			m.asking = true
		case "tab", "shift+tab", "left", "right":
			m.pane = 1 - m.pane
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
			if m.pane == 0 {
				previous := m.profile
				m.profile = moveCursor(m.profile, len(m.profiles), m.pageSize(), k)
				if previous != m.profile {
					m.cursor = 0
				}
			} else {
				m.cursor = moveCursor(m.cursor, len(m.rows()), m.pageSize(), k)
			}
		case " ", "u":
			if r, ok := m.current(); ok && m.pane == 1 {
				m.toggle(r, k == "u")
			}
		case "enter":
			if r, ok := m.current(); ok && m.pane == 1 {
				if len(m.differ(r)) == 0 {
					m.notice = "No settings differences for " + SettingsID(r.entry) + "."
				} else {
					m.detail = true
				}
			}
		}
	}
	return m, nil
}

// loading reports whether the first load is still running (the loader is shown).
func (m Home) loading() bool { return m.step < len(m.steps) && m.err == nil }

func (m Home) View() string {
	if m.loading() {
		return loaderView(m.spin.View(), m.width, m.height)
	}
	width := max(1, m.width)
	fit := func(s string, w int) string { return ansi.Truncate(s, max(1, w), "…") }
	title := lipgloss.NewStyle().Bold(true)
	left := min(20, max(8, width/4))
	right := max(1, width-left-3)
	rows := m.rows()
	var b strings.Builder
	fmt.Fprintln(&b, title.Render(fit("heron scout · this Mac compared with each profile · ● last landed", width)))
	if m.detail {
		return b.String() + m.detailView(width)
	}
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
			if p, ok := m.pending[m.pendingKey(m.profileName(), row.entry)]; ok {
				switch {
				case p.update:
					check = "[~]" // marked to save this Mac's settings
				case p.add:
					check = "[+]" // marked to add
				default:
					check = "[-]" // marked to remove
				}
			}
			prefix := "  "
			if i == m.cursor {
				prefix = "> "
			}
			text := manifest.Format(row.entry)
			switch row.entry.Kind {
			case "app":
				text = filepath.Base(row.entry.Name) + " (" + row.entry.AppName + ")"
			case "settings":
				text = row.entry.Name + " (settings only)"
			}
			line := homeRowStyle(row.state).Bold(i == m.cursor && m.pane == 1).Render(prefix + check + " " + text)
			if len(m.differ(row)) > 0 {
				line += homeRowStyle(homeOutsideProfile).Render(" · settings differ")
			}
			r = fit(line, right)
		} else if n == 0 && len(rows) == 0 {
			r = "No apps"
		}
		fmt.Fprintln(&b, l+strings.Repeat(" ", max(0, left-lipgloss.Width(l)))+" │ "+r)
	}
	legend := homeRowStyle(homeInProfile).Render("green = in profile") + " · " + homeRowStyle(homeOutsideProfile).Render("yellow = not in profile") + " · " + homeRowStyle(homeMissing).Render("red = not on this Mac")
	fmt.Fprintln(&b, fit(legend, width))
	message := m.notice
	if m.busy != "" {
		message = m.spin.View() + " " + m.busy + "…"
		if m.step < len(m.steps) {
			message += fmt.Sprintf(" (%d/%d)", m.step+1, len(m.steps))
		}
		if secs := int(time.Since(m.started).Seconds()); secs > 0 {
			message += fmt.Sprintf(" %ds", secs)
		}
	}
	if m.err != nil {
		message = "Error: " + m.err.Error()
		if m.notice != "" {
			message += " · " + m.notice
		}
	}
	if m.asking {
		message = fmt.Sprintf("Save %d change(s) to the profile files? y Save · n Discard · Esc Back", len(m.pending))
	}
	fmt.Fprintln(&b, fit(message, width))
	fmt.Fprintln(&b, footer(width, "↑↓ Move", "Tab Profiles/Apps", "Space [+] add / [-] remove", "u [~] save this Mac's settings", "Enter Differences", "q Quit"))
	return b.String()
}

// detailView lists how the highlighted app's settings differ between this Mac and the profile.
func (m Home) detailView(width int) string {
	var b strings.Builder
	r, _ := m.current()
	fmt.Fprintln(&b, lipgloss.NewStyle().Bold(true).Render(ansi.Truncate(SettingsID(r.entry)+" settings: this Mac compared with profile "+m.profileName(), max(1, width), "…")))
	fmt.Fprintln(&b, ansi.Truncate("+ only on this Mac · - only in the profile · ~ different", max(1, width), "…"))
	lines := m.differ(r)
	h := max(1, m.height-5)
	for i, l := range lines {
		if i == h {
			fmt.Fprintf(&b, "… %d more\n", len(lines)-h)
			break
		}
		fmt.Fprintln(&b, colorDiff(ansi.Truncate(l, max(1, width), "…")))
	}
	fmt.Fprintln(&b, footer(width, "u [~] save this Mac's settings into the profile", "Esc Back"))
	return b.String()
}

func colorDiff(l string) string {
	t := strings.TrimLeft(l, " ")
	color := ""
	switch {
	case strings.HasPrefix(t, "+"):
		color = "2"
	case strings.HasPrefix(t, "-"):
		color = "1"
	case strings.HasPrefix(t, "~"):
		color = "3"
	default:
		return l
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(l)
}

// Saved is how many marked changes were saved when the screen quit.
func (m Home) Saved() int { return m.saved }
