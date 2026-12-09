package main

import (
	"fmt"
	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/config"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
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
	s := &cobra.Command{Use: "sync", Short: "Review and sync configuration with Git", Args: cobra.NoArgs, RunE: status}
	s.AddCommand(&cobra.Command{Use: "status", Args: cobra.NoArgs, RunE: status})
	var clone, remote, create string
	init := &cobra.Command{Use: "init", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		return e.Init(clone, remote, create)
	}}
	init.Flags().StringVar(&clone, "clone", "", "Clone an existing repository")
	init.Flags().StringVar(&remote, "remote", "", "Push to an existing repository")
	init.Flags().StringVar(&create, "create", "", "Create a private GitHub repository")
	s.AddCommand(init)
	var yes bool
	review := &cobra.Command{Use: "review", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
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
func autoSync(cmd *cobra.Command, p config.Paths, reason string) error {
	e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
	if err != nil {
		return err
	}
	return e.AutoSync(reason)
}
