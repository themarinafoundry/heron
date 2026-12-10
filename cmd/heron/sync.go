package main

import (
	"fmt"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
	"os"
	"strings"
	"time"
)

func syncCommands(root *cobra.Command, p config.Paths) {
	engine := func(cmd *cobra.Command) (*syncengine.Engine, error) {
		return syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
	}
	status := func(cmd *cobra.Command, _ []string) error {
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		return e.Status()
	}
	s := &cobra.Command{Use: "sync", Aliases: []string{"fly"}, Short: "Review and sync configuration with Git", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		if !syncTerminal(cmd.InOrStdin()) || !syncTerminal(cmd.OutOrStdout()) {
			return status(cmd, args)
		}
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		return tui.RunSyncPane(e)
	}}
	s.AddCommand(&cobra.Command{Use: "status", Short: "Show unpushed and incoming changes", Args: cobra.NoArgs, RunE: status})
	var clone, remote, create, useProfile string
	init := &cobra.Command{Use: "init", Short: "Connect this Mac to your sync repository", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if err := syncTools(clone, remote, create); err != nil {
			return err
		}
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		if err = e.Init(clone, remote, create); err != nil || useProfile == "" {
			return err
		}
		return e.UseProfile(useProfile)
	}}
	init.Flags().StringVar(&clone, "clone", "", "Clone an existing repository")
	init.Flags().StringVar(&remote, "remote", "", "Push to an existing repository")
	init.Flags().StringVar(&create, "create", "", "Create a private GitHub repository")
	init.Flags().StringVar(&useProfile, "profile", "", "Use this profile on this Mac, e.g. vm (with --clone)")
	s.AddCommand(init)
	var yes bool
	review := &cobra.Command{Use: "review", Short: "Review and accept changes from your other Macs", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		return e.Review(yes)
	}}
	review.Flags().BoolVar(&yes, "yes", false, "Accept incoming changes")
	s.AddCommand(review)

	var notify bool
	check := &cobra.Command{Use: "check", Short: "Fetch and report incoming changes", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		_, err = e.Check(notify)
		return err
	}}
	check.Flags().BoolVar(&notify, "notify", false, "Notify about new incoming changes")
	s.AddCommand(check)
	var every time.Duration
	var off bool
	schedule := &cobra.Command{Use: "schedule", Short: "Manage background sync checks", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if off && cmd.Flags().Changed("every") {
			return fmt.Errorf("--off and --every cannot be combined")
		}
		scheduler, err := syncengine.NewScheduler(p.State, runner, cmd.OutOrStdout())
		if err != nil {
			return err
		}
		if off {
			return scheduler.Off()
		}
		if cmd.Flags().Changed("every") {
			return scheduler.Install(every)
		}
		return scheduler.Status()
	}}
	schedule.Flags().DurationVar(&every, "every", time.Hour, "Check interval (15m to 24h)")
	schedule.Flags().BoolVar(&off, "off", false, "Remove the scheduled check")
	s.AddCommand(schedule)
	root.AddCommand(s)
}

// syncTools installs what sync init needs before it starts: git always, and the GitHub CLI,
// signed in, when creating the repository or using an HTTPS GitHub URL.
func syncTools(clone, remote, create string) error {
	if err := brew.Tool(runner, "git", "git", "heron uses Git to sync your settings."); err != nil {
		return err
	}
	https := brew.GitHubHTTPS(clone) || brew.GitHubHTTPS(remote)
	if create == "" && !https {
		return nil
	}
	if err := brew.Tool(runner, "gh", "gh", "heron uses the GitHub CLI to create and sign in to your private repository."); err != nil {
		return err
	}
	if create != "" && !https {
		// gh repo create uses gh's own Git protocol for the new remote.
		protocol, _ := runner.Run("gh", "config", "get", "git_protocol", "-h", "github.com")
		https = strings.TrimSpace(string(protocol)) != "ssh"
	}
	return brew.GitHubSignIn(runner, https)
}

func autoSync(cmd *cobra.Command, p config.Paths, reason string) error {
	// The sync pane captures first, then checks GitHub again before explicitly pushing.
	if reason == "capture" && os.Getenv("HERON_SYNC_PANE_CAPTURE") == "1" {
		return nil
	}
	e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
	if err != nil {
		return err
	}
	return e.AutoSync(reason)
}

// syncTerminal checks the command's actual streams, including redirected Cobra I/O.
func syncTerminal(stream any) bool {
	f, ok := stream.(interface{ Fd() uintptr })
	return ok && term.IsTerminal(f.Fd())
}
