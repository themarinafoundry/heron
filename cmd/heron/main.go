package main

import (
	"encoding/json"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
	"github.com/themarinafoundry/heron/internal/ui"
	"github.com/themarinafoundry/heron/recipes"
	"io"
	"os"
	"regexp"
	"strings"
)

var runner brew.Runner = brew.ExecRunner{}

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
	root := &cobra.Command{Use: "heron", Short: "Keep apps and their settings the same across your Macs", Version: version, SilenceUsage: true,
		Long: "heron keeps profiles: app lists with the apps' settings, one file each.\n\n" +
			"  heron scout             compare this Mac with each profile and edit the profiles\n" +
			"  heron land <profile>    make this Mac match a profile: install, uninstall, restore settings\n" +
			"  heron push / pull       share the profiles through a private GitHub repository",
		Args:              cobra.NoArgs,
		RunE:              func(cmd *cobra.Command, args []string) error { return cmd.Help() },
		PersistentPreRunE: needBrew,
	}
	root.AddCommand(&cobra.Command{Use: "scout", Short: "Compare this Mac with each profile and edit the profiles",
		Long: "Show each profile next to this Mac's apps: green is in the profile, yellow is only on this Mac,\n" +
			"red is only in the profile. Space adds an app (with this Mac's settings) or removes it; u saves this\n" +
			"Mac's settings into the profile where they differ; Enter shows the differences. scout only edits the\n" +
			"profile files: heron land installs, heron push shares.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			d, e := brew.Ensure(runner, p.State)
			if e != nil {
				return e
			}
			data, e := homeData(p, d.Brew)
			if e != nil {
				return e
			}
			final, e := tea.NewProgram(tui.NewHome(data), tea.WithAltScreen()).Run()
			if h, ok := final.(tui.Home); ok && h.Saved() > 0 {
				fmt.Printf("Saved %s to the profile files. Share them with heron push; apply one to this Mac with heron land <profile>.\n", plural(h.Saved(), "change", "changes"))
			}
			return e
		}})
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
	var importYes bool
	root.AddCommand(func() *cobra.Command {
		c := &cobra.Command{Use: "import <profile> <file>", Short: "Save a file from heron export as a profile",
			Long: "Save a file made with heron export as profile <profile>. <file> may be a folder holding <profile>.json.\n" +
				"Nothing is installed; heron land <profile> does that.",
			Example: "  heron import vm ~/Desktop/vm.json\n  heron import vm ~/Desktop        # reads ~/Desktop/vm.json\n  heron land vm",
			Args:    cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
				if err := oldImportOrder(args); err != nil {
					return err
				}
				e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
				if err != nil {
					return err
				}
				return e.ImportProfile(args[0], args[1], importYes)
			}}
		c.Flags().BoolVar(&importYes, "yes", false, "Replace an existing profile without asking")
		return c
	}())
	root.AddCommand(&cobra.Command{Use: "export <profile> <file>", Short: "Write a profile to one JSON file to copy to another Mac",
		Long: "Write a profile's app list and saved settings to one JSON file you can copy to another Mac (AirDrop,\n" +
			"USB, email) and load there with heron import <profile> <file>. <file> may be a folder, which gets\n" +
			"<profile>.json. Use - for standard output.",
		Example: "  heron export default ~/Desktop/default.json\n  heron export default ~/Desktop        # writes ~/Desktop/default.json", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
			e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			return e.ExportProfile(args[0], args[1])
		}})
	landCommand(root, p)
	pushPullCommands(root, p)
	recipeCommands(root, p)
	profileCommands(root, p)
	return root, nil
}

// oldImportOrder catches heron import <file> <profile>, the order before 0.3.2: the first
// argument is a file on disk and the second isn't.
func oldImportOrder(args []string) error {
	first, err1 := os.Stat(args[0])
	_, err2 := os.Stat(args[1])
	if err1 == nil && !first.IsDir() && os.IsNotExist(err2) {
		return fmt.Errorf("the profile name comes first: heron import %s %s", args[1], args[0])
	}
	return nil
}
