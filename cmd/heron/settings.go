package main

import (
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

// recipeCommands adds heron recipes check, a hidden check of the built-in recipes.
func recipeCommands(root *cobra.Command, p config.Paths) {
	recipeCmd := &cobra.Command{Use: "recipes", Short: "Validate built-in and custom app recipes"}
	recipeCmd.AddCommand(&cobra.Command{Use: "check", Short: "Validate and inspect embedded recipes", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		all, err := recipes.Load(p.Config)
		if err != nil {
			return err
		}
		e, err := makeSettingsEngine(p.Config)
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

// makeSettingsEngine reads and writes saved settings in dir, an expanded profile.
func makeSettingsEngine(dir string) (*settings.Engine, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	pol, err := policy.New(home)
	if err != nil {
		return nil, err
	}
	return &settings.Engine{Home: home, Config: dir, Runner: runner, Policy: pol, AppRoots: settingsAppRoots}, nil
}

func customSource(locations []string, source string) bool {
	for _, loc := range locations {
		clean := strings.TrimSuffix(loc, "/")
		if source == clean || strings.HasPrefix(source, clean+"/") || (strings.HasPrefix(clean, "~/Library/Preferences/") && source == strings.TrimSuffix(filepath.Base(clean), ".plist")) {
			return true
		}
	}
	return false
}

// inlineComment finds TOML comments without treating quoted hash characters as comments.
