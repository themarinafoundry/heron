package sync

import (
	"errors"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"howett.net/plist"
)

const scheduleLabel = "dev.heron.sync"
const schedulePath = "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

type launchAgent struct {
	Label                string
	ProgramArguments     []string
	StartInterval        int
	RunAtLoad            bool
	ProcessType          string
	LowPriorityIO        bool
	StandardOutPath      string
	StandardErrorPath    string
	EnvironmentVariables map[string]string
}

// Scheduler manages the per-user launch agent. LaunchAgents and UID can be
// overridden to exercise it without touching the user's launchd session.
type Scheduler struct {
	Runner              brew.Runner
	Out                 io.Writer
	State, LaunchAgents string
	UID                 int
	Executable          func() (string, error)
}

func NewScheduler(state string, runner brew.Runner, out io.Writer) (*Scheduler, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Scheduler{Runner: runner, Out: out, State: state, LaunchAgents: filepath.Join(home, "Library", "LaunchAgents"), UID: os.Getuid(), Executable: os.Executable}, nil
}
func (s *Scheduler) path() string   { return filepath.Join(s.LaunchAgents, scheduleLabel+".plist") }
func (s *Scheduler) domain() string { return fmt.Sprintf("gui/%d", s.UID) }
func (s *Scheduler) bootout() error {
	out, err := s.Runner.Run("launchctl", "bootout", s.domain()+"/"+scheduleLabel)
	if err == nil {
		return nil
	}
	message := strings.ToLower(string(out) + " " + err.Error())
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		message += " " + strings.ToLower(string(exitErr.Stderr))
	}
	if strings.Contains(message, "not loaded") || strings.Contains(message, "could not find service") || strings.Contains(message, "could not find specified service") {
		return nil
	}
	return fmt.Errorf("launchctl bootout: %w", err)
}

func (s *Scheduler) Install(interval time.Duration) error {
	if interval < 15*time.Minute || interval > 24*time.Hour || interval%time.Second != 0 {
		return fmt.Errorf("interval must be between 15m and 24h, in whole seconds")
	}
	exe, err := s.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	exe = stableExecutable(exe)
	tmp, _ := filepath.EvalSymlinks(os.TempDir())
	rel, relErr := filepath.Rel(tmp, exe)
	if (tmp != "" && relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))) || strings.Contains(exe, "go-build") {
		fmt.Fprintln(s.Out, "warning: executable is in a temporary or go-build directory and may disappear")
	}
	log, err := filepath.Abs(filepath.Join(s.State, "logs", "sync-check.log"))
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	// GIT_TERMINAL_PROMPT=0 makes a missing credential fail fast instead of hanging the job.
	env := map[string]string{"PATH": schedulePath, "HOME": home, "GIT_TERMINAL_PROMPT": "0"}
	for _, key := range []string{"HERON_CONFIG_DIR", "HERON_STATE_DIR"} {
		if value, ok := os.LookupEnv(key); ok {
			env[key] = value
		}
	}
	agent := launchAgent{Label: scheduleLabel, ProgramArguments: []string{exe, "sync", "check", "--notify"}, StartInterval: int(interval / time.Second), RunAtLoad: false, ProcessType: "Background", LowPriorityIO: true, StandardOutPath: log, StandardErrorPath: log, EnvironmentVariables: env}
	data, err := plist.MarshalIndent(agent, plist.XMLFormat, "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(log), 0700); err != nil {
		return err
	}
	if err = os.MkdirAll(s.LaunchAgents, 0755); err != nil {
		return err
	}
	if err = s.bootout(); err != nil {
		return err
	}
	if err = os.WriteFile(s.path(), data, 0644); err != nil {
		return err
	}
	if _, err = s.Runner.Run("launchctl", "bootstrap", s.domain(), s.path()); err != nil {
		return fmt.Errorf("launchctl bootstrap: %w", err)
	}
	fmt.Fprintf(s.Out, "sync schedule installed: every %s\n", interval)
	return nil
}

// stableExecutable maps a Homebrew Cellar path (removed by brew upgrade and cleanup)
// to the prefix's bin link, which survives upgrades.
func stableExecutable(exe string) string {
	i := strings.Index(exe, "/Cellar/")
	if i < 0 {
		return exe
	}
	link := filepath.Join(exe[:i], "bin", filepath.Base(exe))
	if target, err := filepath.EvalSymlinks(link); err == nil && target == exe {
		return link
	}
	return exe
}
func (s *Scheduler) Off() error {
	if err := s.bootout(); err != nil {
		return err
	}
	if err := os.Remove(s.path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Fprintln(s.Out, "sync schedule off")
	return nil
}

type ScheduleInfo struct {
	Installed bool
	Interval  time.Duration
	LastRun   time.Time
}

// Info reads the installed schedule without invoking launchctl.
func (s *Scheduler) Info() (ScheduleInfo, error) {
	var result ScheduleInfo
	data, err := os.ReadFile(s.path())
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	var agent launchAgent
	if _, err = plist.Unmarshal(data, &agent); err != nil {
		return result, fmt.Errorf("read sync schedule: %w", err)
	}
	result.Installed = true
	result.Interval = time.Duration(agent.StartInterval) * time.Second
	info, err := os.Stat(filepath.Join(s.State, "logs", "sync-check.log"))
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.LastRun = info.ModTime()
	return result, nil
}
func (s *Scheduler) Status() error {
	info, err := s.Info()
	if err != nil {
		return err
	}
	if !info.Installed {
		fmt.Fprintln(s.Out, "sync schedule: not installed")
		return nil
	}
	fmt.Fprintf(s.Out, "sync schedule: installed\ninterval: %s\n", info.Interval)
	if info.LastRun.IsZero() {
		fmt.Fprintln(s.Out, "last run: never")
	} else {
		fmt.Fprintf(s.Out, "last run (log modified): %s\n", info.LastRun.Format(time.RFC3339))
	}
	return nil
}
