package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"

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
			if pr.Active {
				mark, name = ui.OK("* "), ui.Name(pr.Name)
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
		Short: "List profiles: separate app lists and settings, such as one for a VM",
		Long: "A profile is a separate heron file with its own app list and settings. The default profile is\n" +
			"profiles/default.json; others are profiles/<name>.json. Each Mac uses one profile, and the configuration\n" +
			"folder is its expanded copy. Profiles sync and export like everything else.",
		Args: cobra.NoArgs,
		RunE: list,
	}
	profile.AddCommand(&cobra.Command{Use: "list", Short: "List profiles; * marks the one this Mac uses", Args: cobra.NoArgs, RunE: list})

	var from string
	var all bool
	create := &cobra.Command{
		Use:     "create <name>",
		Short:   "Make a profile from some of your apps and their settings",
		Example: "  heron profile create vm             # pick apps with Space, confirm with Enter\n  heron profile create work --all     # start from everything",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := engine(cmd)
			if err != nil {
				return err
			}
			source := from
			if source == "" {
				source = e.Profile()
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
	create.Flags().StringVar(&from, "from", "", "Profile to pick from (default: the one this Mac uses)")
	create.Flags().BoolVar(&all, "all", false, "Include every app without asking")
	profile.AddCommand(create)

	profile.AddCommand(&cobra.Command{
		Use:   "use <name>",
		Short: "Switch this Mac to a profile (default is profiles/default.json)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := engine(cmd)
			if err != nil {
				return err
			}
			if err := e.UseProfile(args[0]); err != nil {
				return err
			}
			offerApply(cmd)
			return nil
		},
	})
	profile.AddCommand(&cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, err := engine(cmd)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Delete profile %s? It is removed for every Mac that syncs. y/N ", args[0])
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

// offerApply asks, in a terminal, to install the profile's apps and restore its settings
// right away, so switching profiles also brings files like ~/.zshrc. land and restore
// skip what already matches and restore asks y/N for each app that would change.
func offerApply(cmd *cobra.Command) {
	if !syncTerminal(cmd.InOrStdin()) || !syncTerminal(cmd.OutOrStdout()) {
		fmt.Fprintln(cmd.OutOrStdout(), "Install its apps and restore its settings with heron sync, then l Pull.")
		return
	}
	fmt.Fprint(cmd.OutOrStdout(), "Install missing apps and restore settings on this Mac? [y/N] ")
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if a := strings.TrimSpace(strings.ToLower(line)); a != "y" && a != "yes" {
		fmt.Fprintln(cmd.OutOrStdout(), "Later: heron sync, then l Pull.")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), err)
		return
	}
	for _, args := range [][]string{{"land", "--all"}, {"restore"}} {
		c := exec.Command(exe, args...)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "heron %s: %v\n", strings.Join(args, " "), err)
			return
		}
	}
}
