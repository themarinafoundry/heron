package main

import (
	"encoding/json"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"github.com/themarinafoundry/heron/internal/status"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
	"github.com/themarinafoundry/heron/internal/ui"
	"github.com/themarinafoundry/heron/recipes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var runner brew.Runner = brew.ExecRunner{}

func entries(p config.Paths) ([]manifest.Entry, error) {
	a, e := manifest.Read(p.Manifest(), false)
	if e != nil {
		return nil, e
	}
	b, e := manifest.Read(p.Machine(), true)
	if e != nil {
		return nil, e
	}
	tags, e := config.Lines(filepath.Join(p.State, "tags"))
	if e != nil {
		return nil, e
	}
	return manifest.Effective(append(a, b...), tags), nil
}
func printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(v)
}
func parseBrewfile(out []byte, warnings io.Writer) ([]string, []string, error) {
	var e error
	re := regexp.MustCompile(`^(tap|brew|cask|vscode|go|cargo|npm|uv) "([^"]+)"`)
	mas := regexp.MustCompile(`^mas "([^"]+)", id: ([0-9]+)`)
	var lines []string
	var sources []string
	for _, l := range strings.Split(string(out), "\n") {
		if m := re.FindStringSubmatch(l); m != nil {
			x := manifest.Entry{Kind: m[1], Name: m[2], Service: strings.Contains(l, "restart_service:")}
			if x.Kind == "cask" || x.Kind == "brew" {
				x.Settings, e = recipes.Match(x.Kind, x.Name)
				if e != nil {
					return nil, nil, e
				}
			}
			lines = append(lines, manifest.Format(x))
			sources = append(sources, "Brewfile dump")
		} else if m := mas.FindStringSubmatch(l); m != nil {
			lines = append(lines, "mas "+m[2]+" "+m[1])
			sources = append(sources, "Brewfile dump")
		} else if strings.TrimSpace(l) != "" && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			fmt.Fprintf(warnings, "Skipping unsupported Brewfile line: %s\n", l)
		}
	}
	return lines, sources, nil
}

func adoptionAction(prediction string) string {
	if strings.HasPrefix(prediction, "adopt OK") {
		if brew.Confirm("Adopt?") {
			return "--adopt"
		}
		return ""
	}
	fmt.Println("Adoption may fail because the app's version could not be verified or does not match the cask.")
	switch brew.ReadAnswer("[s]kip (default) / [a]dopt anyway / [f]orce reinstall (replaces the app; ~/Library preferences kept): ") {
	case "a":
		return "--adopt"
	case "f":
		return "--force"
	}
	return ""
}

func main() {
	cmd, e := root()
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	cmd.SetErrPrefix(ui.ErrPrefix())
	hideCommands(cmd)
	if e := cmd.Execute(); e != nil {
		os.Exit(1)
	}
}
func root() (*cobra.Command, error) {
	p, e := config.Get()
	if e != nil {
		return nil, e
	}
	root := &cobra.Command{Use: "heron", Short: "Manage apps across Macs", Version: version, SilenceUsage: true, RunE: func(cmd *cobra.Command, args []string) error {
		d, e := brew.Ensure(runner, p.State)
		if e != nil {
			return e
		}
		es, e := entries(p)
		if os.IsNotExist(e) {
			es = nil
		} else if e != nil {
			return e
		}
		engine, e := makeSettingsEngine(p)
		if e != nil {
			return e
		}
		syncer, e := syncengine.New(p, runner, io.Discard, strings.NewReader(""))
		if e != nil {
			return e
		}
		scheduler, e := syncengine.NewScheduler(p.State, runner, io.Discard)
		if e != nil {
			return e
		}
		_, e = tea.NewProgram(tui.New(tui.Data{Settings: engine, Sync: syncer, Scheduler: scheduler, Entries: es, Runner: runner, Bin: d.Brew, State: p.State, Manifest: p.Manifest(), Reload: func() ([]manifest.Entry, error) {
			es, err := entries(p)
			if os.IsNotExist(err) {
				return nil, nil
			}
			return es, err
		}, Load: func() ([]scan.App, error) { return scan.Apps(runner, d.Brew, p.State) }}), tea.WithAltScreen()).Run()
		return e
	}}
	var jsonFlag bool
	doctor := &cobra.Command{Use: "doctor", Short: "Check that Homebrew is installed and up to date", RunE: func(cmd *cobra.Command, args []string) error {
		if jsonFlag {
			return printJSON(brew.Inspect(runner, p.State))
		}
		_, e := brew.Ensure(runner, p.State)
		return e
	}}
	doctor.Flags().BoolVar(&jsonFlag, "json", false, "Output JSON")
	root.AddCommand(doctor)
	var scanJSON bool
	sc := &cobra.Command{Use: "hunt", Aliases: []string{"scan"}, Short: "Find apps installed on this Mac", RunE: func(cmd *cobra.Command, args []string) error {
		bin, e := brew.Find()
		if e != nil {
			return e
		}
		a, e := scan.Apps(runner, bin, p.State)
		if e != nil {
			return e
		}
		if scanJSON {
			return printJSON(a)
		}
		for _, v := range a {
			token := ""
			if v.Cask != nil {
				token = v.Cask.Token
			}
			fmt.Printf("%s\t%s\t%s\n", v.Path, token, v.Prediction)
		}
		return nil
	}}
	sc.Flags().BoolVar(&scanJSON, "json", false, "Output JSON")
	root.AddCommand(sc)
	root.AddCommand(&cobra.Command{Use: "catch <kind> <name> [flags]", Aliases: []string{"add"}, Short: "Add an app to the list", Example: "  heron catch cask zed +settings\n  heron catch brew redis +service\n  heron catch mas 497799835 Xcode", DisableFlagParsing: true, Args: func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			return nil // flag parsing is off so "+settings" passes through; handle help by hand
		}
		return cobra.MinimumNArgs(2)(cmd, args)
	}, RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			return cmd.Help()
		}
		x, e := manifest.ParseLine(strings.Join(args, " "))
		if e != nil {
			return e
		}
		if e = manifest.Add(p.Manifest(), x); e != nil {
			return e
		}
		return autoSync(cmd, p, "add")
	}})
	root.AddCommand(&cobra.Command{Use: "release [kind] <name>", Aliases: []string{"remove"}, Short: "Remove an app from the list", Args: cobra.RangeArgs(1, 2), RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 2 {
			if err := manifest.Remove(p.Manifest(), args[1], args[0]); err != nil {
				return err
			}
			return autoSync(cmd, p, "remove")
		}
		if err := manifest.Remove(p.Manifest(), args[0]); err != nil {
			return err
		}
		return autoSync(cmd, p, "remove")
	}})
	root.AddCommand(&cobra.Command{Use: "trust <tap>", Short: "Trust a third-party Homebrew tap on this Mac", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		bin, err := brew.Find()
		if err != nil {
			return err
		}
		fmt.Println(ui.Name(args[0]), ui.Dim(brew.TapSource(args[0])))
		fmt.Println(ui.Dim("Trusting a tap lets Homebrew install and run its formulae and casks on this Mac."))
		if !brew.Confirm("Trust Homebrew tap " + ui.Name(args[0]) + "?") {
			return nil
		}
		// Homebrew keeps the trust store; heron reads it back with `brew trust --json=v1`.
		return runner.Interactive(bin, "trust", "--tap", args[0])
	}})
	for _, action := range []string{"adopt", "reinstall"} {
		action := action
		short := "Let Homebrew take over an app installed outside it"
		if action == "reinstall" {
			short = "Replace an app installed outside Homebrew with the cask"
		}
		root.AddCommand(&cobra.Command{Use: action + " <cask>", Short: short, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			bin, err := brew.Find()
			if err != nil {
				return err
			}
			prompt := "Adopt existing app for cask " + args[0] + "?"
			options := []string{"install", "--cask", "--adopt", args[0]}
			if action == "reinstall" {
				prompt = "Replace the existing app for " + args[0] + "? Preferences in ~/Library are kept"
				options[2] = "--force"
			}
			if !brew.Confirm(prompt) {
				return nil
			}
			return runner.Interactive(bin, options...)
		}})
	}
	var planJSON bool
	plan := &cobra.Command{Use: "survey", Aliases: []string{"plan"}, Short: "Preview what would change", RunE: func(cmd *cobra.Command, args []string) error {
		es, e := entries(p)
		if e != nil {
			return e
		}
		bin, e := brew.Find()
		if e != nil {
			return e
		}
		apps, e := scan.Apps(runner, bin, p.State)
		if e != nil {
			return e
		}
		items, e := status.Plan(runner, bin, es, brew.LoadTrust(runner, bin), apps)
		if e != nil {
			return e
		}
		if planJSON {
			return printJSON(items)
		}
		for _, item := range items {
			fmt.Printf("%s %s: %s", item.Kind, item.Name, item.Status)
			if item.Prediction != "" {
				fmt.Printf(" (%s)", item.Prediction)
			}
			fmt.Println()
		}

		return nil
	}}
	plan.Flags().BoolVar(&planJSON, "json", false, "Output JSON")
	root.AddCommand(plan)
	var only string
	var dry, landAll bool
	var landProfile string
	apply := &cobra.Command{Use: "land [app...]", Aliases: []string{"apply"}, Short: "Install apps from the list on this Mac", Long: "Install apps from the list. With no arguments heron shows what is not installed yet and lets you\n" + "choose; --all installs everything without asking. Name apps to install just those. Afterwards heron\n" + "offers to restore the saved settings of what it installed.", Example: "  heron land            # choose from what is missing\n  heron land --all      # install everything\n  heron land ghostty    # just Ghostty, then offer its settings", RunE: func(cmd *cobra.Command, args []string) error {
		if only != "" && only != "brew" && only != "adopt" {
			return fmt.Errorf("--only must be brew or adopt")
		}
		if landAll && len(args) > 0 {
			return fmt.Errorf("use --all or app names, not both")
		}
		all, otherProfile, e := profileEntries(p, landProfile)
		if e != nil {
			return e
		}
		if otherProfile {
			fmt.Println(ui.Dim("Installing from profile " + landProfile + "'s list. This Mac keeps its current profile."))
		}
		es := all
		if len(args) > 0 {
			if es, e = pickEntries(all, args); e != nil {
				if otherProfile {
					return fmt.Errorf("profile %s: %w", landProfile, e)
				}
				return e
			}
			es = brew.WithTaps(es, all)
		}
		bin, e := brew.Find()
		if e != nil {
			return e
		}
		if !dry {
			d, err := brew.Ensure(runner, p.State)
			if err != nil {
				return err
			}
			bin = d.Brew
		}
		trusted := brew.LoadTrust(runner, bin)

		var candidates []scan.App
		if only != "brew" {
			if !dry {
				fmt.Println(ui.Dim("Looking for apps installed outside Homebrew…"))
			}
			apps, err := scan.Apps(runner, bin, p.State)
			if err != nil {
				return err
			}
			wanted := map[string]bool{}
			for _, x := range es {
				if x.Kind == "cask" {
					wanted[x.Name] = true
				}
			}
			for _, app := range apps {
				if app.Cask != nil && func() bool {
					for token := range wanted {
						if status.Same(token, app.Cask.Token) {
							return true
						}
					}
					return false
				}() {
					candidates = append(candidates, app)
				}
			}
		}
		if dry {
			if only != "adopt" {
				fmt.Print(brew.Brewfile(es, trusted))
				if taps, _ := brew.UntrustedTaps(trusted, es); len(taps) > 0 {
					fmt.Println(ui.Warn("Not trusted on this Mac yet:"), strings.Join(taps, ", "), ui.Dim("(heron land will offer to trust them)"))
				}
			}
			for _, app := range candidates {
				fmt.Printf("%s → %s: %s\n", app.Path, app.Cask.Token, app.Prediction)
			}
			return nil
		}
		var landed []manifest.Entry
		if only != "adopt" {
			adoptTokens := map[string]bool{}
			for _, app := range candidates {
				adoptTokens[app.Cask.Token] = true
			}
			var install []manifest.Entry
			for _, x := range es {
				if x.Kind == "cask" && func() bool {
					for token := range adoptTokens {
						if status.Same(token, x.Name) {
							return true
						}
					}
					return false
				}() {
					continue
				}
				install = append(install, x)
			}
			if len(install) > 0 {
				fmt.Println(ui.Dim("Checking what's already installed…"))
				items, err := status.Plan(runner, bin, install, trusted, nil)
				if err != nil {
					return err
				}
				choices := toInstall(items)
				apps := 0
				for _, c := range choices {
					if c.entry.Kind != "tap" {
						apps++
					}
				}
				fmt.Println(ui.Dim(fmt.Sprintf("%d of %d already installed.", len(items)-len(choices), len(items))))
				install = nil
				switch {
				case apps == 0 && len(choices) == 0:
					fmt.Println(ui.OK("✓ Everything is installed."))
				case len(args) > 0 || landAll:
					for _, c := range choices {
						install = append(install, c.entry)
					}
				case !interactive():
					return fmt.Errorf("%s not installed; choose in a terminal, or run heron land --all (everything) or heron land <app>", plural(apps, "app is", "apps are"))
				default:
					picked, ok, err := chooseInstall(choices)
					if err != nil {
						return err
					}
					if !ok {
						fmt.Println(ui.Dim("Nothing installed."))
						return nil
					}
					install = picked
				}
				install = brew.WithTaps(install, es)
			}
			if taps, items := brew.UntrustedTaps(trusted, install); len(taps) > 0 {
				if left := brew.OfferTrust(runner, bin, taps, items); len(left) > 0 {
					fmt.Println(ui.Dim("Trust one later with: heron trust <tap>"))
				}
				trusted = brew.LoadTrust(runner, bin)
				var keep []manifest.Entry
				var skipped []string
				for _, x := range install {
					if trusted.Trusted(x) {
						keep = append(keep, x)
					} else {
						skipped = append(skipped, x.Name)
					}
				}
				if len(skipped) > 0 {
					fmt.Println(ui.Warn("Not installing (tap not trusted):"), strings.Join(skipped, ", "))
				}
				install = keep
			}
			var names []string
			for _, x := range install {
				if x.Kind != "tap" {
					names = append(names, x.Name)
				}
			}
			if len(install) > 0 {
				if len(names) > 0 {
					fmt.Printf("%s %s\n", ui.Warn(fmt.Sprintf("Installing (%d):", len(names))), strings.Join(names, ", "))
				}
				f, err := os.CreateTemp("", "heron-Brewfile-*")
				if err != nil {
					return err
				}
				defer os.Remove(f.Name())
				if _, err = f.WriteString(brew.Brewfile(install, trusted)); err != nil {
					f.Close()
					return err
				}
				if err = f.Close(); err != nil {
					return err
				}
				// --verbose shows Homebrew's own download and install progress.
				if err = runner.Interactive(bin, "bundle", "install", "--verbose", "--file="+f.Name(), "--no-upgrade"); err != nil {
					return err
				}
				fmt.Println(ui.OK("✓ Homebrew finished installing."))
			}
			landed = install
			if len(args) > 0 {
				// Named apps may already have been installed; their settings can still be restored.
				landed = es
			}
		}
		for _, app := range candidates {
			fmt.Printf("%s → %s: %s\n", app.Path, app.Cask.Token, app.Prediction)
			action := adoptionAction(app.Prediction)

			if action != "" {
				if err := runner.Interactive(bin, "install", "--cask", action, app.Cask.Token); err != nil {
					return err
				}
			}
		}
		if only != "adopt" && !dry {
			if otherProfile {
				if len(landed) > 0 {
					fmt.Println(ui.Dim("Settings restore from the profile this Mac uses. To use " + landProfile + "'s settings: heron profile use " + landProfile + ", then heron restore"))
				}
			} else {
				offerRestore(cmd, p, landed)
			}
		}
		return nil
	}}
	apply.Flags().BoolVar(&landAll, "all", false, "Install everything in the list without choosing")
	apply.Flags().StringVar(&landProfile, "profile", "", "Install from another profile's list without switching this Mac to it")
	apply.Flags().StringVar(&only, "only", "", "brew or adopt")
	apply.Flags().BoolVar(&dry, "dry-run", false, "Print plan only")
	root.AddCommand(apply)
	root.AddCommand(&cobra.Command{Use: "drift", Short: "List apps on this Mac that are not in the list", RunE: func(cmd *cobra.Command, args []string) error {
		es, e := entries(p)
		if e != nil {
			return e
		}
		bin, e := brew.Find()
		if e != nil {
			return e
		}
		drift, e := status.Drift(runner, bin, es)
		if e != nil {
			return e
		}
		for _, x := range drift {
			fmt.Println(x.Kind, x.Name)
		}

		return nil
	}})
	var force, all bool
	var importYes bool
	var importProfile string
	imp := &cobra.Command{Use: "import [file]", Short: "Create the list from what is installed, or load a heron export file", Example: "  heron import                         # build heron.txt from the apps on this Mac\n  heron import ~/Desktop/heron.json    # load a file made with heron export", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			return e.ImportProfile(args[0], importProfile, importYes)
		}
		if _, e := os.Stat(p.Manifest()); e == nil && !force {
			return fmt.Errorf("%s already exists; use --force", p.Manifest())
		} else if e != nil && !os.IsNotExist(e) {
			return e
		}
		bin, e := brew.Find()
		if e != nil {
			return e
		}
		out, e := runner.Run(bin, "bundle", "dump", "--file=-")
		if e != nil {
			return e
		}
		lines, sources, e := parseBrewfile(out, os.Stderr)
		if e != nil {
			return e
		}

		apps, e := scan.Apps(runner, bin, p.State)
		if e != nil {
			return e
		}
		known := map[string]bool{}
		for _, line := range lines {
			x, err := manifest.ParseLine(line)
			if err == nil {
				known[x.Kind+":"+x.Name] = true
			}
		}
		for _, app := range apps {
			if app.MAS {
				fmt.Fprintf(os.Stderr, "App Store suggestion (find its numeric ID): %s\n", app.Path)
				continue
			}
			if app.Cask == nil {
				fmt.Fprintf(os.Stderr, "No cask match: %s\n", app.Path)
				continue
			}
			x := manifest.Entry{Kind: "cask", Name: app.Cask.Token}
			if known[x.Kind+":"+x.Name] {
				continue
			}

			x.Settings, e = recipes.Match(x.Kind, x.Name)
			if e != nil {
				return e
			}
			lines = append(lines, manifest.Format(x))
			sources = append(sources, "found in "+app.Path)
			known[x.Kind+":"+x.Name] = true
		}
		if !all {
			choices := make([]tui.Choice, len(lines))
			for i, line := range lines {
				choices[i].Text = line + "  (" + sources[i] + ")"
			}
			selected, ok, err := tui.Select(choices)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			kept := []string{}
			for i, c := range selected {
				if c.Selected {
					kept = append(kept, lines[i])
				}
			}
			lines = kept
		}

		if e = os.MkdirAll(p.Config, 0755); e != nil {
			return e
		}
		if err := os.WriteFile(p.Manifest(), []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
			return err
		}
		return autoSync(cmd, p, "import")
	}}
	imp.Flags().BoolVar(&importYes, "yes", false, "Apply an export file without asking")
	imp.Flags().StringVar(&importProfile, "profile", "", "Save the file as this profile instead of applying it to this Mac's")
	imp.Flags().BoolVar(&force, "force", false, "Overwrite manifest")
	imp.Flags().BoolVar(&all, "all", false, "Import all entries")
	root.AddCommand(imp)
	var exportProfile string
	export := &cobra.Command{Use: "export <file>", Short: "Write the app list and captured settings to one JSON file", Long: "Write the app list, custom settings locations and captured settings to one JSON file you can copy\nto another Mac (AirDrop, USB, email) and load there with heron import <file>. Use - for standard output.", Example: "  heron capture\n  heron export ~/Desktop/heron.json", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
		if err != nil {
			return err
		}
		return e.ExportProfile(exportProfile, args[0])
	}}
	export.Flags().StringVar(&exportProfile, "profile", "", "Export this profile (default: the one this Mac uses)")
	root.AddCommand(export)
	settingsCommands(root, p)
	syncCommands(root, p)
	profileCommands(root, p)
	uninstallCommand(root, p)
	return root, nil
}
