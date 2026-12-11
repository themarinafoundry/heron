package main

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/config"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
	"github.com/themarinafoundry/heron/internal/ui"
)

func profileCommands(root *cobra.Command, p config.Paths) {
	engine := func(cmd *cobra.Command) (*syncengine.Engine, error) {
		return syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
	}
	list := func(cmd *cobra.Command, _ []string) error {
		e, err := engine(cmd)
		if err != nil {
			return err
		}
		profiles, err := e.Profiles()
		if err != nil {
			return err
		}
		for _, pr := range profiles {
			mark := "  "
			name := pr.Name
			if pr.Landed {
				mark, name = ui.OK("● "), ui.Name(pr.Name)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s%s  %d apps  %s\n", mark, name, pr.Apps, ui.Dim(pr.File))
		}
		if len(profiles) < 2 {
			fmt.Fprintln(cmd.OutOrStdout(), ui.Dim("Make another with: heron profile create <name>"))
		}
		return nil
	}
	profile := &cobra.Command{
		Use:   "profile",
		Short: "List, create and delete profiles: app lists with their settings",
		Long: "A profile is one file, profiles/<name>.json, with an app list and the apps' saved settings.\n" +
			"Edit profiles with heron scout, apply one to this Mac with heron land <profile>, and share them\n" +
			"with heron push and heron pull. ● marks the profile last landed on this Mac.",
		Args: cobra.NoArgs,
		RunE: list,
	}
	profile.AddCommand(&cobra.Command{Use: "list", Short: "List profiles; ● marks the one last landed on this Mac", Args: cobra.NoArgs, RunE: list})

	var from string
	var all bool
	create := &cobra.Command{
		Use:     "create <name>",
		Short:   "Make a profile, empty or from some apps of another profile",
		Example: "  heron profile create vm                    # empty; add apps with heron scout\n  heron profile create vm --from default     # pick apps with Space, confirm with Enter\n  heron profile create work --from default --all",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := engine(cmd)
			if err != nil {
				return err
			}
			source := from
			if source == "" {
				if err := e.CreateProfile(args[0], "", nil); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Add apps to it with heron scout.")
				return nil
			}
			apps, err := e.ProfileChoices(source)
			if err != nil {
				return err
			}
			picked := apps
			if !all {
				choices := make([]tui.Choice, len(apps))
				for i, a := range apps {
					choices[i].Text = a.String()
				}
				selected, ok, err := tui.Select(choices)
				if err != nil {
					return err
				}
				if !ok {
					return nil
				}
				picked = nil
				for i, c := range selected {
					if c.Selected {
						picked = append(picked, apps[i])
					}
				}
			}
			return e.CreateProfile(args[0], source, picked)
		},
	}
	create.Flags().StringVar(&from, "from", "", "Profile to pick apps and settings from")
	create.Flags().BoolVar(&all, "all", false, "With --from, include every app without asking")
	profile.AddCommand(create)

	profile.AddCommand(&cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := engine(cmd)
			if err != nil {
				return err
			}
			if err := e.HasProfile(args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Delete profile %s? After heron push it is gone for every Mac. Apps stay installed. y/N ", args[0])
			var answer string
			fmt.Fscanln(cmd.InOrStdin(), &answer)
			if answer != "y" && answer != "yes" {
				return nil
			}
			return e.DeleteProfile(args[0])
		},
	})
	root.AddCommand(profile)
}
