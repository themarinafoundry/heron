package main

import (
	"fmt"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/recipes"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

var appTable = regexp.MustCompile(`(?m)^[ \t]*\[\[app\]\][ \t]*(?:#.*)?$`)

func addSettingsCommands(parent *cobra.Command, p config.Paths) {
	var cask, bundle string
	var quit bool
	add := &cobra.Command{Use: "add <app name> <location>...", Args: cobra.MinimumNArgs(2), Short: "Add settings locations", RunE: func(cmd *cobra.Command, args []string) error {
		return editCustom(cmd, p, args[0], args[1:], false, recipes.CustomApp{Name: args[0], Cask: cask, BundleID: bundle, QuitFirst: quit})
	}}
	add.Flags().StringVar(&cask, "cask", "", "Homebrew cask for a new app")
	add.Flags().StringVar(&bundle, "bundle-id", "", "Bundle identifier for a new app")
	add.Flags().BoolVar(&quit, "quit-first", false, "Require the app to quit before restoring")
	parent.AddCommand(add)
	parent.AddCommand(&cobra.Command{Use: "remove <app name> [location...]", Args: cobra.MinimumNArgs(1), Short: "Remove settings locations or an app", RunE: func(cmd *cobra.Command, args []string) error {
		return editCustom(cmd, p, args[0], args[1:], true, recipes.CustomApp{})
	}})
}
func editCustom(cmd *cobra.Command, p config.Paths, name string, locations []string, remove bool, fresh recipes.CustomApp) error {
	path := filepath.Join(p.Config, "app-settings.toml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if remove {
			return fmt.Errorf("app %q not found", name)
		}
		data = []byte(recipes.CustomHeader)
	} else if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	for i, loc := range locations {
		locations[i] = recipes.HomeRelative(home, loc)
	}
	apps, err := recipes.ParseCustom(data, home)
	if err != nil {
		return fmt.Errorf("app-settings.toml: %w", err)
	}
	index := -1
	for i, a := range apps {
		if strings.EqualFold(a.Name, name) {
			index = i
			break
		}
	}
	if remove && index < 0 {
		return fmt.Errorf("app %q not found", name)
	}
	if index >= 0 && !remove && (cmd.Flags().Changed("cask") || cmd.Flags().Changed("bundle-id") || cmd.Flags().Changed("quit-first")) {
		return fmt.Errorf("flags apply only to a new app")
	}
	if !remove {
		probe := fresh
		if index >= 0 {
			probe = apps[index]
		}
		probe.Locations = locations
		encoded, er := recipes.EncodeCustom(probe)
		if er != nil {
			return er
		}
		if _, er = recipes.ParseCustom([]byte(encoded), home); er != nil {
			return er
		}
	}
	var a recipes.CustomApp
	if index < 0 {
		a = fresh
	} else {
		a = apps[index]
	}
	if remove {
		if len(locations) == 0 {
			a.Locations = nil
		} else {
			wanted := map[string]bool{}
			for _, loc := range locations {
				wanted[filepath.Clean(loc)] = true
			}
			var keep []string
			for _, loc := range a.Locations {
				if wanted[filepath.Clean(loc)] {
					delete(wanted, filepath.Clean(loc))
				} else {
					keep = append(keep, loc)
				}
			}
			if len(wanted) > 0 {
				return fmt.Errorf("one or more locations not found for %s", name)
			}
			a.Locations = keep
		}
	} else {
		seen := map[string]bool{}
		for _, loc := range a.Locations {
			seen[filepath.Clean(loc)] = true
		}
		for _, loc := range locations {
			if !seen[filepath.Clean(loc)] {
				a.Locations = append(a.Locations, loc)
				seen[filepath.Clean(loc)] = true
			}
		}
	}
	var result string
	spans := appTable.FindAllStringIndex(string(data), -1)
	if index < 0 {
		block, er := recipes.EncodeCustom(a)
		if er != nil {
			return er
		}
		result = strings.TrimRight(string(data), "\n") + "\n\n" + block
	} else {
		if index >= len(spans) {
			return fmt.Errorf("cannot edit app-settings.toml: unsupported table layout")
		}
		start := spans[index][0]
		end := len(data)
		if index+1 < len(spans) {
			end = spans[index+1][0]
		}
		// Retain comments in the modified table, including inline comments.
		var comments []string
		for _, line := range strings.Split(string(data[start:end]), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				comments = append(comments, line)
			} else if comment := inlineComment(line); comment != "" {
				comments = append(comments, comment)
			}
		}
		block := ""
		if len(a.Locations) > 0 {
			var er error
			block, er = recipes.EncodeCustom(a)
			if er != nil {
				return er
			}
		}
		if len(comments) > 0 {
			block = strings.Join(comments, "\n") + "\n" + block
		}
		result = string(data[:start]) + block + "\n" + string(data[end:])
	}
	if _, err = recipes.ParseCustom([]byte(result), home); err != nil {
		return err
	}
	if err = os.MkdirAll(p.Config, 0755); err != nil {
		return err
	}
	if err = os.WriteFile(path, []byte(result), 0644); err != nil {
		return err
	}
	if remove {
		fmt.Fprintln(cmd.OutOrStdout(), "Removed settings locations; existing exclusions and snapshots were left alone.")
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Settings locations saved for %s.\n", name)
	}
	reason := "settings add"
	if remove {
		reason = "settings remove"
	}
	return autoSync(cmd, p, reason)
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
func inlineComment(line string) string {
	var quote rune
	escaped := false
	for i, ch := range line {
		if escaped {
			escaped = false
			continue
		}
		if quote == '"' && ch == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch == '#' {
			return line[i:]
		}
	}
	return ""
}
