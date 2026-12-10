package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
)

type syncPaneEngine interface {
	Ready() bool
	Compare() (syncengine.Comparison, error)
	Push() error
	Pull() (syncengine.Incoming, error)
}

type syncPaneMsg struct {
	kind       string
	comparison syncengine.Comparison
	incoming   syncengine.Incoming
	err        error
}

type syncPaneProcessMsg struct {
	kind string
	err  error
}

// SyncPane is the standalone sync view used by heron sync and heron fly.
type SyncPane struct {
	engine                                  syncPaneEngine
	executable                              string
	config, state                           string
	execProcess                             func(*exec.Cmd, tea.ExecCallback) tea.Cmd
	comparison                              syncengine.Comparison
	width, height, scroll                   int
	setup, busy, loaded, help, offerRestore bool
	spin                                    spinner.Model // shown, without text, while busy
	inputKind                               string
	input                                   textinput.Model
	status                                  string
	err                                     error
}

// NewSyncPane builds a pane without fetching or changing the repository.
func NewSyncPane(e *syncengine.Engine, executable string) SyncPane {
	// Engine commands print progress outside a TUI; this pane owns its status line.
	quiet := *e
	quiet.Out = io.Discard
	initialized := e.Ready()
	return SyncPane{engine: &quiet, executable: executable, config: e.Paths.Config, state: e.Paths.State,
		execProcess: tea.ExecProcess, width: 80, height: 24, setup: !initialized, busy: initialized, spin: newLoader()}
}

// RunSyncPane opens the pane and restores the terminal when it closes.
func RunSyncPane(e *syncengine.Engine) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(NewSyncPane(e, executable), tea.WithAltScreen(), tea.WithInput(e.In), tea.WithOutput(e.Out)).Run()
	return err
}

func (m SyncPane) Init() tea.Cmd {
	if m.setup {
		return m.spin.Tick
	}
	return tea.Batch(m.spin.Tick, m.compare("compare"))
}

func (m SyncPane) compare(kind string) tea.Cmd {
	return func() tea.Msg { c, err := m.engine.Compare(); return syncPaneMsg{kind: kind, comparison: c, err: err} }
}

func (m SyncPane) process(kind string, args ...string) tea.Cmd {
	c := exec.Command(m.executable, args...)
	c.Env = append(os.Environ(), "HERON_CONFIG_DIR="+m.config, "HERON_STATE_DIR="+m.state)
	if kind == "capture" {
		c.Env = append(c.Env, "HERON_SYNC_PANE_CAPTURE=1")
	}
	// Keep subprocess error details (including sync init's Git hints) visible after
	// Bubble Tea restores the pane, while still printing them in the child terminal.
	var stderr bytes.Buffer
	c.Stderr = io.MultiWriter(os.Stderr, &stderr)
	return m.execProcess(c, func(err error) tea.Msg {
		if detail := strings.TrimSpace(ansi.Strip(stderr.String())); err != nil && detail != "" {
			err = fmt.Errorf("%w: %s", err, detail)
		}
		return syncPaneProcessMsg{kind: kind, err: err}
	})
}

func (m SyncPane) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case spinner.TickMsg:
		// The spinner keeps turning; View shows it only while busy.
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(v)
		return m, cmd
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
		m.scroll = min(m.scroll, max(0, len(m.diffLines())-m.pageSize()))
	case syncPaneMsg:
		m.busy = false
		if v.err != nil {
			m.err = v.err
			return m, nil
		}
		m.err = nil
		switch v.kind {
		case "compare", "prepush":
			if m.status == "Fetching GitHub…" {
				m.status = ""
			}
			m.comparison, m.loaded, m.setup = v.comparison, true, !v.comparison.Initialized
			m.scroll = min(m.scroll, max(0, len(m.diffLines())-m.pageSize()))
			if v.kind == "prepush" {
				if m.comparison.Incoming > 0 {
					m.err = fmt.Errorf("GitHub has changes from another Mac; Pull first")
					m.status = ""
					return m, nil
				}
				m.busy, m.status = true, "Capturing this Mac's app settings…"
				return m, m.process("capture", "capture")
			}
		case "push":
			m.status, m.busy = "Pushed to GitHub.", true
			return m, m.compare("compare")
		case "pull":
			// Offer even when nothing new arrived: this Mac may never have restored the
			// profile (a new Mac, or one that switched profiles), so settings like ~/.zshrc
			// would otherwise never reach it. land and restore skip what already matches.
			m.status, m.offerRestore = "Nothing new on GitHub.", true
			if v.incoming.Count > 0 {
				m.status = "Pulled from GitHub."
			}
			m.busy = true
			return m, m.compare("compare")
		}
	case syncPaneProcessMsg:
		m.busy = false
		if v.err != nil {
			m.err = fmt.Errorf("%s: %w", v.kind, v.err)
			m.status = ""
			return m, nil
		}
		m.err = nil
		switch v.kind {
		case "init":
			m.inputKind, m.status, m.busy = "", "Fetching GitHub…", true
			m.setup = !m.engine.Ready()
			return m, m.compare("compare")
		case "capture":
			m.busy, m.status = true, "Pushing…"
			return m, func() tea.Msg { return syncPaneMsg{kind: "push", err: m.engine.Push()} }
		case "land":
			m.busy, m.status = true, "Restoring changed settings…"
			return m, m.process("restore", "restore")
		case "restore":
			m.busy, m.status = true, "Apps installed and settings restored."
			return m, m.compare("compare")
		}
	case tea.KeyMsg:
		k := v.String()
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		if m.inputKind != "" && !m.busy {
			switch k {
			case "esc":
				m.inputKind = ""
				return m, nil
			case "enter":
				value := strings.TrimSpace(m.input.Value())
				if value == "" {
					if m.inputKind == "create" {
						value = "heron-config"
					} else {
						m.err = fmt.Errorf("Enter a repository URL")
						return m, nil
					}
				}
				m.busy, m.err, m.status = true, nil, "Connecting…"
				return m, m.process("init", "sync", "init", "--"+m.inputKind, value)
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(v)
			return m, cmd
		}
		if k == "q" || k == "esc" {
			return m, tea.Quit
		}
		if k == "?" {
			m.help = !m.help
			return m, nil
		}
		if m.busy {
			return m, nil
		}
		if m.offerRestore {
			m.offerRestore = false
			if k == "y" || k == "Y" {
				m.busy, m.status, m.err = true, "Installing new apps…", nil
				return m, m.process("land", "land", "--all")
			}
			return m, nil
		}
		if m.setup {
			if k == "c" || k == "o" {
				m.input = textinput.New()
				m.input.CharLimit, m.input.Width = 2048, max(10, m.width-6)
				m.inputKind, m.input.Placeholder = "create", "heron-config"
				if k == "o" {
					m.inputKind, m.input.Placeholder = "clone", "https://github.com/owner/repo.git"
				}
				m.err = nil
				return m, m.input.Focus()
			}
			return m, nil
		}
		switch k {
		case "up", "k":
			m.scroll--
		case "down", "j":
			m.scroll++
		case "pgup":
			m.scroll -= m.pageSize()
		case "pgdown":
			m.scroll += m.pageSize()
		case "g", "home":
			m.scroll = 0
		case "G", "end":
			m.scroll = len(m.diffLines())
		case "r":
			m.busy, m.status, m.err = true, "Fetching GitHub…", nil
			return m, m.compare("compare")
		case "p":
			if !m.loaded {
				return m, nil
			}
			m.busy, m.status, m.err = true, "Checking GitHub…", nil
			return m, m.compare("prepush")
		case "l":
			if !m.loaded {
				return m, nil
			}
			m.busy, m.status, m.err = true, "Pulling…", nil
			return m, func() tea.Msg { in, err := m.engine.Pull(); return syncPaneMsg{kind: "pull", incoming: in, err: err} }
		}
		m.scroll = min(max(0, m.scroll), max(0, len(m.diffLines())-m.pageSize()))
	}
	return m, nil
}

func (m SyncPane) pageSize() int {
	n := 7
	if m.help {
		n += 2
	}
	if m.offerRestore {
		n++
	}
	if m.err != nil {
		n += strings.Count(m.err.Error(), "\n")
	}
	return max(1, m.height-n)
}

func (m SyncPane) diffLines() []string {
	var out []string
	for _, file := range m.comparison.Files {
		header := file.Path
		if file.Profile != "" {
			header = "profile " + file.Profile + ": " + header
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, header)
		out = append(out, file.Lines...)
	}
	return out
}

func syncPaneLine(line string) string {
	style := lipgloss.NewStyle()
	switch {
	case strings.HasPrefix(line, "+ "):
		style = style.Foreground(lipgloss.Color("2"))
	case strings.HasPrefix(line, "- "):
		style = style.Foreground(lipgloss.Color("1"))
	default:
		style = style.Bold(true)
	}
	return style.Render(line)
}

func (m SyncPane) View() string {
	var b strings.Builder
	fmt.Fprintln(&b, lipgloss.NewStyle().Bold(true).Render("heron sync"))
	if m.setup {
		fmt.Fprintln(&b, "\nConnect heron to a private GitHub repository")
		if m.inputKind != "" {
			label := "Repository name (default heron-config)"
			if m.inputKind == "clone" {
				label = "Repository URL"
			}
			fmt.Fprintln(&b, "\n"+label+"\n"+m.input.View())
		}
	} else {
		lines := m.diffLines()
		if m.loaded {
			hosts := strings.Join(m.comparison.Hosts, ", ")
			if hosts == "" {
				hosts = "GitHub"
			}
			fmt.Fprintf(&b, "%d local commit(s) to push, %d incoming commit(s) from %s\n", m.comparison.Unpushed, m.comparison.Incoming, hosts)
			fmt.Fprintln(&b, "+ only on this Mac   - only on GitHub")
		}
		fmt.Fprintln(&b)
		if m.loaded && len(lines) == 0 {
			fmt.Fprintln(&b, "This Mac and GitHub match.")
		}
		start := min(m.scroll, max(0, len(lines)-m.pageSize()))
		for _, line := range lines[start:min(len(lines), start+m.pageSize())] {
			fmt.Fprintln(&b, syncPaneLine(ansi.Truncate(line, max(1, m.width), "…")))
		}
	}
	switch {
	case m.err != nil:
		fmt.Fprintln(&b, lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Render(m.err.Error()))
	case m.busy:
		fmt.Fprintln(&b, m.spin.View()) // the loader is the circle alone, no text
	default:
		fmt.Fprintln(&b, m.status)
	}
	if m.offerRestore {
		fmt.Fprintln(&b, "Install missing apps and restore settings on this Mac? y/N")
	}
	if m.help {
		fmt.Fprintln(&b, "↑↓/j/k move | PgUp/PgDn page | g/G top/bottom | r refresh | q quit\nPush captures settings first. Pull brings GitHub's changes to this Mac.")
	}
	if m.setup {
		if m.inputKind != "" {
			fmt.Fprintln(&b, footer(m.width, "Enter Connect", "Esc Back"))
		} else {
			fmt.Fprintln(&b, footer(m.width, "c Create private repo", "o Clone existing", "? Help", "q Quit"))
		}
	} else {
		fmt.Fprintln(&b, footer(m.width, "↑↓ Move", "p Push", "l Pull", "? Help", "q Quit"))
	}
	return b.String()
}
