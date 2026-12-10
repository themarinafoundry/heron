package tui

import (
	"fmt"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type syncModel struct {
	info     syncengine.StatusInfo
	schedule syncengine.ScheduleInfo
	incoming *syncengine.Incoming
	fetched  time.Time
	status   string
	scroll   int
	busy     bool
}
type syncMsg struct {
	kind     string
	info     syncengine.StatusInfo
	schedule syncengine.ScheduleInfo
	incoming *syncengine.Incoming
	fetched  time.Time
	status   string
	err      error
}

func (m Model) loadSync() tea.Cmd {
	e, scheduler := m.data.Sync, m.data.Scheduler
	return func() tea.Msg {
		if e == nil {
			return syncMsg{kind: "summary"}
		}
		info, err := e.Summary()
		var sched syncengine.ScheduleInfo
		if err == nil && scheduler != nil {
			sched, err = scheduler.Info()
		}
		return syncMsg{kind: "summary", info: info, schedule: sched, err: err}
	}
}
func (m Model) updateSyncMsg(v syncMsg) (tea.Model, tea.Cmd) {
	m.sync.busy = false
	if v.err != nil {
		if v.kind == "accepted" {
			m.sync.incoming = nil
		}
		m.sync.status = v.err.Error()
		return m, nil
	}
	switch v.kind {
	case "summary":
		m.sync.info, m.sync.schedule = v.info, v.schedule
	case "fetch":
		m.sync.incoming, m.sync.fetched, m.sync.scroll = v.incoming, v.fetched, 0
		m.sync.status = fmt.Sprintf("Fetched %d incoming change(s)", v.incoming.Count)
		return m, m.loadSync()
	case "accepted":
		m.sync.incoming = nil
		m.sync.status = v.status
		return m, m.loadSync()
	case "done":
		m.sync.status = v.status
		return m, m.loadSync()
	}
	return m, nil
}
func (m Model) updateSyncKey(k string) (tea.Model, tea.Cmd) {
	s := &m.sync
	if s.busy {
		return m, nil
	}
	switch k {
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
		s.scroll = moveCursor(s.scroll, len(m.syncLines()), m.pageSize(), k)
	case "/":
		m.filtering = true
		s.scroll = 0
	case "r":
		return m, m.loadSync()
	case "f":
		if m.data.Sync == nil {
			s.status = "Sync unavailable"
			break
		}
		s.busy, s.status, s.incoming = true, "Fetching…", nil
		e := m.data.Sync
		return m, func() tea.Msg {
			in, err := e.Incoming()
			return syncMsg{kind: "fetch", incoming: &in, fetched: time.Now(), err: err}
		}
	case "p":
		if m.data.Sync == nil || !s.info.Initialized {
			s.status = "Sync is not set up"
			break
		}
		s.busy, s.status = true, "Syncing…"
		e := m.data.Sync
		return m, func() tea.Msg {
			err := e.AutoSync("manual sync")
			return syncMsg{kind: "done", status: "Manual sync complete", err: err}
		}
	case "a":
		if s.incoming == nil {
			s.status = "Fetch first to review incoming changes"
			break
		}
		if s.incoming.Count == 0 {
			s.status = "No incoming changes to accept"
			break
		}
		in, e := *s.incoming, m.data.Sync
		m.confirm = fmt.Sprintf("Accept %d incoming change(s)? y/N", in.Count)
		m.action = func() tea.Cmd {
			return func() tea.Msg {
				err := e.Accept(in)
				status := "Incoming changes accepted"
				if in.AppsChanged {
					status += " • Apps changed: press 1 for the Homebrew tab to install"
				}
				if in.SettingsChanged {
					status += " • Settings changed: press 3, then R to restore"
				}
				return syncMsg{kind: "accepted", status: status, err: err}
			}
		}
	case "s":
		if m.data.Scheduler == nil {
			s.status = "Schedule unavailable"
			break
		}
		scheduler, installed := m.data.Scheduler, s.schedule.Installed
		if installed {
			m.confirm = "Turn off sync schedule? y/N"
		} else {
			m.confirm = "Install hourly sync schedule? y/N"
		}
		m.action = func() tea.Cmd {
			return func() tea.Msg {
				var err error
				status := "Schedule off"
				if installed {
					err = scheduler.Off()
				} else {
					err = scheduler.Install(time.Hour)
					status = "Hourly schedule installed"
				}
				return syncMsg{kind: "done", status: status, err: err}
			}
		}
	}
	return m, nil
}
func (m Model) syncLines() []string {
	lines := m.allSyncLines()
	if m.filter == "" {
		return lines
	}
	var filtered []string
	for _, line := range lines {
		if strings.Contains(strings.ToLower(line), strings.ToLower(m.filter)) {
			filtered = append(filtered, line)
		}
	}
	return filtered
}
func (m Model) allSyncLines() []string {
	s := m.sync
	if !s.info.Initialized {
		return []string{"Sync is not set up — run `heron sync init --create <name>` or `--clone <url>` in a terminal"}
	}
	fetched := "not fetched in this session"
	if !s.fetched.IsZero() {
		fetched = s.fetched.Format(time.RFC3339)
	}
	schedule := "not installed"
	if s.schedule.Installed {
		schedule = "every " + s.schedule.Interval.String()
		if !s.schedule.LastRun.IsZero() {
			schedule += ", last run " + s.schedule.LastRun.Format(time.RFC3339)
		}
	}
	lines := []string{"Sync initialized", "Remote: " + s.info.Remote, "Branch: " + s.info.Branch, fmt.Sprintf("Unpushed: %d", s.info.Unpushed), fmt.Sprintf("Incoming: %d (fetch: %s)", s.info.Incoming, fetched), "Last approved: " + s.info.LastApproved, "Last notified: " + s.info.LastNotified, "Schedule: " + schedule, "", "Incoming"}
	if s.incoming == nil {
		return append(lines, "Fetch to review changes")
	}
	if s.incoming.Count == 0 {
		return append(lines, "Up to date")
	}
	lines = append(lines, "Commits:")
	for _, l := range s.incoming.Log {
		lines = append(lines, "  "+l)
	}
	for _, group := range []struct {
		name  string
		lines []string
	}{{"HIGH", s.incoming.Groups.High}, {"MEDIUM", s.incoming.Groups.Medium}, {"LOW", s.incoming.Groups.Low}} {
		if len(group.lines) > 0 {
			lines = append(lines, group.name)
			for _, l := range group.lines {
				lines = append(lines, "  "+l)
			}
		}
	}
	return lines
}
func (m Model) viewSync() string {
	var b strings.Builder
	lines := m.syncLines()
	h := m.height - 6
	if h < 1 {
		h = 1
	}
	start := 0
	if m.sync.scroll >= h {
		start = m.sync.scroll - h + 1
	}
	if start >= len(lines) {
		start = len(lines) - 1
	}
	if start < 0 {
		start = 0
	}
	end := start + h
	if end > len(lines) {
		end = len(lines)
	}
	group := ""
	for i, line := range lines {
		if line == "HIGH" || line == "MEDIUM" || line == "LOW" {
			group = line
		}
		if i < start || i >= end {
			continue
		}
		style := lipgloss.NewStyle().MaxWidth(m.width)
		if group == "HIGH" {
			style = style.Foreground(lipgloss.Color("1")).Bold(true)
		}
		if group == "MEDIUM" {
			style = style.Foreground(lipgloss.Color("3"))
		}
		if i == m.sync.scroll {
			style = style.Bold(true).Background(lipgloss.Color("238"))
			line = "> " + line
		} else {
			line = "  " + line
		}
		fmt.Fprintln(&b, style.Render(line))
	}
	if m.sync.status != "" {
		fmt.Fprintln(&b, m.sync.status)
	}
	if m.confirm != "" {
		fmt.Fprintln(&b, m.confirm)
	}
	if m.help {
		fmt.Fprintln(&b, "↑↓/j/k move | PgUp/PgDn page | Home/End or g/G top/bottom | ←→/Tab tabs | 1–4 tabs | f fetch | p push | a accept | s schedule | r refresh | / search | Esc clear | q quit")
	}
	fmt.Fprintln(&b, footer(m.width, "↑↓ Move", "f Fetch", "a Accept", "p Push", "s Schedule", "←→ Tabs", "/ Search", "? Help", "q Quit"))
	return b.String()
}
