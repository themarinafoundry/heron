package main

import (
	"bufio"
	"fmt"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/internal/settings"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func settingsCommands(root *cobra.Command, p config.Paths) {

	selectRecipe := func(token string) (recipes.Recipe, error) {
		all, err := recipes.Load(p.Config)
		if err != nil {
			return recipes.Recipe{}, err
		}
		for _, r := range all {
			alias := false
			for _, group := range r.CustomGroups {
				if strings.EqualFold(token, group.Name) {
					alias = true
					break
				}
			}
			if alias || strings.EqualFold(token, r.Cask) || strings.EqualFold(token, filepath.Base(r.Cask)) || strings.EqualFold(token, r.Name) {
				return r, nil
			}
		}
		return recipes.Recipe{}, fmt.Errorf("no recipe for %s", token)
	}
	printItems := func(cmd *cobra.Command, items []settings.Item) {
		for _, it := range items {
			state := ""
			if it.Blocked {
				state = " [policy: " + it.Rule + "]"
			} else if it.Excluded {
				state = " [excluded]"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s:%s = %s%s\n", it.Source, it.Key, it.Display, state)
		}
	}
	settingsCmd := &cobra.Command{Use: "settings <app>", Short: "Inspect recipe settings (read-only)", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		r, err := selectRecipe(args[0])
		if err != nil {
			return err
		}
		e, err := makeSettingsEngine(p)
		if err != nil {
			return err
		}
		items, warnings, err := e.InspectWithWarnings(r)
		if err != nil {
			return err
		}
		printItems(cmd, items)
		for _, warning := range warnings {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning)
		}
		return nil
	}}
	root.AddCommand(settingsCmd)
	addSettingsCommands(settingsCmd, p)

	selectRecipes := func(args []string) ([]recipes.Recipe, error) {
		if len(args) == 0 {
			return recipes.Load(p.Config)
		}
		var selected []recipes.Recipe
		seen := map[string]bool{}
		for _, arg := range args {
			r, err := selectRecipe(arg)
			if err != nil {
				return nil, err
			}
			if !seen[r.Cask] {
				selected = append(selected, r)
				seen[r.Cask] = true
			}
		}
		return selected, nil
	}
	var dryRun bool
	capture := &cobra.Command{Use: "capture [app...]", Short: "Capture app preferences", RunE: func(cmd *cobra.Command, args []string) error {
		all, err := selectRecipes(args)
		if err != nil {
			return err
		}
		e, err := makeSettingsEngine(p)
		if err != nil {
			return err
		}
		// Check every app before saving any: a file with a secret stops the whole capture,
		// so nothing half-saved can be pushed.
		var secrets []settings.Secret
		for _, r := range all {
			found, err := e.FileSecrets(r)
			if err != nil {
				return err
			}
			secrets = append(secrets, found...)
		}
		if len(secrets) > 0 {
			cmd.SilenceUsage = true
			return &settings.SecretsError{Secrets: secrets}
		}
		for _, r := range all {
			snap, warnings, err := e.Snapshot(r)
			if err != nil {
				return err
			}
			for _, warning := range warnings {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %s\n", r.Cask, warning)
			}
			if !snap.Installed {
				if len(args) > 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "%s: not installed\n", r.Cask)
				}
				continue
			}
			dir := filepath.Join(p.Config, "settings", filepath.Base(r.Cask))
			if dryRun {
				writes, removes, err := settings.SnapshotChanges(dir, snap)
				if err != nil {
					return err
				}
				for _, path := range writes {
					fmt.Fprintf(cmd.OutOrStdout(), "write %s\n", filepath.Join(dir, path))
					for _, section := range snap.Sections {
						if section.Path == path {
							for _, item := range section.Items {
								if !item.Blocked && !item.Excluded {
									fmt.Fprintf(cmd.OutOrStdout(), "  %s = %s\n", item.Key, item.Display)
								}
							}
						}
					}
				}
				for _, path := range removes {
					fmt.Fprintf(cmd.OutOrStdout(), "remove %s\n", filepath.Join(dir, path))
				}
			} else if err := settings.WriteSnapshot(dir, snap); err != nil {
				return err
			}
		}
		if !dryRun {
			return autoSync(cmd, p, "capture")
		}
		return nil
	}}
	capture.Flags().BoolVar(&dryRun, "dry-run", false, "Print files and captured values without writing")
	root.AddCommand(capture)
	var restoreDry, restoreYes bool
	restore := &cobra.Command{Use: "restore [app...]", Short: "Merge captured preferences into this Mac", RunE: func(cmd *cobra.Command, args []string) error {
		all, err := selectRecipes(args)
		if err != nil {
			return err
		}
		e, err := makeSettingsEngine(p)
		if err != nil {
			return err
		}
		_ = e.LoadInstalled("brew")
		reader := bufio.NewReader(cmd.InOrStdin())
		var failures []string
		for _, r := range all {
			// Only apps with a saved snapshot are candidates; check that before installation
			// so a bare `heron restore` stays quiet about apps that were never captured.
			dir := filepath.Join(p.Config, "settings", filepath.Base(r.Cask))
			st, er := os.Stat(dir)
			if os.IsNotExist(er) {
				if len(args) > 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "%s: no snapshot\n", r.Cask)
				}
				continue
			}
			if er != nil {
				return er
			}
			if !st.IsDir() {
				return fmt.Errorf("%s: snapshot is not a directory", r.Cask)
			}
			if !e.Installed(r) {
				if len(args) == 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "%s: not installed, skipped\n", r.Cask)
					continue
				}
				fmt.Fprintf(cmd.OutOrStdout(), "note: %s is not installed; restoring explicitly requested app\n", r.Cask)
			}
			diffs, er := e.Diff(r)
			if er != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", r.Cask, er))
				continue
			}
			if len(diffs) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: up to date\n", r.Cask)
				continue
			}
			for _, section := range diffs {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", r.Cask, section.Source)
				if section.Warning != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), section.Warning+": "+r.Cask+": "+section.Source)
				}
				for _, change := range section.Changes {
					switch change.Kind {
					case '+':
						fmt.Fprintf(cmd.OutOrStdout(), "+ %s = %s\n", change.Key, change.Repo)
					case '-':
						fmt.Fprintf(cmd.OutOrStdout(), "= %s = %s (local only, kept)\n", change.Key, change.Local)
					case '~':
						fmt.Fprintf(cmd.OutOrStdout(), "~ %s: %s → %s\n", change.Key, change.Local, change.Repo)
					}
				}
			}
			if r.QuitFirst {
				running, checkErr := e.Running(r)
				if checkErr != nil {
					failures = append(failures, fmt.Sprintf("%s: cannot check running app: %v", r.Cask, checkErr))
					continue
				}
				if running {
					if restoreDry {
						fmt.Fprintf(cmd.OutOrStdout(), "note: %s is running; quit it before restoring\n", r.Cask)
					} else {
						failures = append(failures, fmt.Sprintf("%s is running; quit it and run restore again", r.Cask))
						continue
					}
				}
			}
			plan, er := e.PlanRestore(r)
			if er != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", r.Cask, er))
				continue
			}
			if len(plan.Actions) == 0 {
				snap, _, snapErr := e.Snapshot(r)
				if snapErr == nil && !snap.Installed {
					fmt.Fprintf(cmd.OutOrStdout(), "%s: not installed\n", r.Cask)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "%s: no applicable changes\n", r.Cask)
				}
				continue
			}
			for _, action := range plan.Actions {
				fmt.Fprintf(cmd.OutOrStdout(), "  touch %s\n", action.Description)
			}
			if restoreDry {
				continue
			}
			if !restoreYes {
				fmt.Fprintf(cmd.OutOrStdout(), "Restore %s? [y/N] ", r.Cask)
				answer, _ := reader.ReadString('\n')
				answer = strings.ToLower(strings.TrimSpace(answer))
				if answer != "y" && answer != "yes" {
					continue
				}
			}
			backup, er := e.ApplyRestore(r, p.State, plan, func(path string) { fmt.Fprintf(cmd.OutOrStdout(), "backup %s\n", path) })
			if er != nil {
				failures = append(failures, fmt.Sprintf("%s: restore failed (backup %s): %v", r.Cask, backup, er))
				continue
			}
			keys, files := 0, 0
			for _, a := range plan.Actions {
				keys += a.Keys
				if a.Target != "" {
					files++
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %d keys written, %d files written; backup %s\n", r.Cask, keys, files, backup)
		}
		if len(failures) > 0 {
			return fmt.Errorf("%s", strings.Join(failures, "\n"))
		}
		return nil
	}}
	restore.Flags().BoolVar(&restoreDry, "dry-run", false, "Show changes without writing")
	restore.Flags().BoolVar(&restoreYes, "yes", false, "Restore without confirmation")
	root.AddCommand(restore)
	root.AddCommand(&cobra.Command{Use: "diff [app...]", Short: "Compare local preferences with captured settings", RunE: func(cmd *cobra.Command, args []string) error {
		all, err := selectRecipes(args)
		if err != nil {
			return err
		}
		e, err := makeSettingsEngine(p)
		if err != nil {
			return err
		}
		for _, r := range all {
			diffs, err := e.Diff(r)
			if err != nil {
				return err
			}
			for _, section := range diffs {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", r.Cask, section.Source)
				if section.Warning != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), section.Warning+": "+r.Cask+": "+section.Source)
				}
				for _, change := range section.Changes {
					switch change.Kind {
					case '+':
						fmt.Fprintf(cmd.OutOrStdout(), "+ %s = %s\n", change.Key, change.Repo)
					case '-':
						fmt.Fprintf(cmd.OutOrStdout(), "- %s = %s\n", change.Key, change.Local)
					case '~':
						fmt.Fprintf(cmd.OutOrStdout(), "~ %s: %s → %s\n", change.Key, change.Local, change.Repo)
					}
				}
			}
		}
		return nil
	}})
	recipeCmd := &cobra.Command{Use: "recipes", Short: "Validate built-in and custom app recipes"}
	recipeCmd.AddCommand(&cobra.Command{Use: "check", Short: "Validate and inspect embedded recipes", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		all, err := recipes.Load(p.Config)
		if err != nil {
			return err
		}
		e, err := makeSettingsEngine(p)
		if err != nil {
			return err
		}
		bad := false
		for _, r := range all {
			items, warnings, err := e.InspectWithWarnings(r)
			if err != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "%s (%s): inspection failed: %v\n", r.Cask, r.Status, err)
				bad = true
				continue
			}
			if len(items) == 0 && len(warnings) == 0 && r.Status != "custom" && len(r.CustomGroups) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s (%s): not installed\n", r.Cask, r.Status)
				continue
			}
			blocked := 0
			for _, item := range items {
				if item.Blocked {
					blocked++
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s (%s): %d items, %d blocked\n", r.Cask, r.Status, len(items), blocked)
			for _, warning := range warnings {
				fmt.Fprintf(cmd.OutOrStdout(), "  warning: %s\n", warning)
			}

			if r.Status != "custom" {
				for _, group := range r.CustomGroups {
					customItems, customBlocked := 0, 0
					for _, item := range items {
						if customSource(group.Locations, item.Source) {
							customItems++
							if item.Blocked {
								customBlocked++
							}
						}
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%s (custom): %d items, %d blocked", group.Name, customItems, customBlocked)
					if customBlocked > 0 {
						fmt.Fprint(cmd.OutOrStdout(), " (warning; masked)")
					}
					fmt.Fprintln(cmd.OutOrStdout())
					blocked -= customBlocked
				}
			} else if blocked > 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "  warning: blocked values are masked and never synced")
			}
			if r.Status == "verified" && blocked > 0 {
				bad = true
			}
		}
		if bad {
			return fmt.Errorf("recipe check failed")
		}
		return nil
	}})
	root.AddCommand(recipeCmd)
}

var settingsAppRoots []string

func makeSettingsEngine(p config.Paths) (*settings.Engine, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	pol, err := policy.New(home)
	if err != nil {
		return nil, err
	}
	return &settings.Engine{Home: home, Config: p.Config, Runner: runner, Policy: pol, AppRoots: settingsAppRoots}, nil
}
