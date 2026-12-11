package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
	"github.com/themarinafoundry/heron/internal/scan"
	"github.com/themarinafoundry/heron/internal/settings"
	"github.com/themarinafoundry/heron/internal/status"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
	"github.com/themarinafoundry/heron/internal/tui"
	"github.com/themarinafoundry/heron/internal/ui"
	"github.com/themarinafoundry/heron/recipes"
)

// interactive reports whether heron can show a picker: both stdin and stdout are terminals.
var interactive = func() bool {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		st, err := f.Stat()
		if err != nil || st.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// entriesAt reads an expanded profile's app list with this Mac's machine list, filtered by
// this Mac's tags.
func entriesAt(p config.Paths, dir string) ([]manifest.Entry, error) {
	a, err := manifest.Read(filepath.Join(dir, "heron.txt"), true)
	if err != nil {
		return nil, err
	}
	b, err := manifest.Read(filepath.Join(dir, "machines", filepath.Base(p.Machine())), true)
	if err != nil {
		return nil, err
	}
	tags, err := config.Lines(filepath.Join(p.State, "tags"))
	if err != nil {
		return nil, err
	}
	return manifest.Effective(append(a, b...), tags), nil
}

// sameApp reports whether two entries name the same app, allowing a tap prefix or a
// renamed cask.
func sameApp(a, b manifest.Entry) bool {
	if a.Kind != b.Kind {
		return false
	}
	if strings.EqualFold(a.Name, b.Name) {
		return true
	}
	if a.Kind == "cask" {
		return status.Same(a.Name, b.Name)
	}
	return strings.EqualFold(filepath.Base(a.Name), filepath.Base(b.Name))
}

// landStep is one change heron land can make: install, uninstall or restore settings.
type landStep struct {
	kind    string // "install", "uninstall" or "settings"
	entry   manifest.Entry
	recipe  recipes.Recipe
	note    string
	pending bool // settings of an app this run installs, restored after the install
}

func (s landStep) String() string {
	switch s.kind {
	case "install":
		t := "+ " + s.entry.Kind + " " + s.entry.Name
		if s.entry.AppName != "" {
			t += " (" + s.entry.AppName + ")"
		}
		t += "  install"
		if s.note != "" {
			t += " · " + s.note
		}
		return t
	case "uninstall":
		return "- " + s.entry.Kind + " " + s.entry.Name + "  uninstall · not in the profile"
	}
	return "~ " + filepath.Base(s.recipe.Cask) + " settings  restore · " + s.note
}

// landPlan is every difference between this Mac and a profile.
type landPlan struct {
	steps   []landStep
	outside []string // profile apps installed outside Homebrew, left alone
}

func (l landPlan) count(kind string) int {
	n := 0
	for _, s := range l.steps {
		if s.kind == kind {
			n++
		}
	}
	return n
}

// toInstall picks what land can install from status results: missing entries, entries
// blocked by an untrusted tap, and kinds heron cannot check, which Homebrew skips when they
// are already there. Taps come along with the apps that need them (brew.WithTaps).
func toInstall(items []status.Item) []landStep {
	var out []landStep
	for _, it := range items {
		switch {
		case it.Kind == "tap":
		case it.Status == "missing":
			out = append(out, landStep{kind: "install", entry: it.Entry})
		case strings.HasPrefix(it.Status, "blocked"):
			out = append(out, landStep{kind: "install", entry: it.Entry, note: "tap not trusted yet"})
		case it.Status == "unknown":
			out = append(out, landStep{kind: "install", entry: it.Entry, note: "not checked; Homebrew skips it if installed"})
		}
	}
	return out
}

// toolFor is what Homebrew installs for entries of a kind: npm packages need Node, and so on.
var toolFor = map[string]manifest.Entry{
	"npm":    {Kind: "brew", Name: "node"},
	"go":     {Kind: "brew", Name: "go"},
	"cargo":  {Kind: "brew", Name: "rust"},
	"uv":     {Kind: "brew", Name: "uv"},
	"mas":    {Kind: "brew", Name: "mas"},
	"vscode": {Kind: "cask", Name: "visual-studio-code"},
}

// toUninstall lists what Homebrew installed on request (a Brewfile dump) that the profile
// doesn't list. heron itself, and tools the profile's entries need, are never on it.
func toUninstall(dump []byte, es []manifest.Entry) ([]landStep, error) {
	lines, _, err := parseBrewfile(dump, io.Discard)
	if err != nil {
		return nil, err
	}
	keep := append([]manifest.Entry(nil), es...)
	for _, x := range es {
		if t, ok := toolFor[x.Kind]; ok {
			keep = append(keep, t)
		}
	}
	es = keep
	var out []landStep
	for _, l := range lines {
		x, err := manifest.ParseLine(l)
		if err != nil || (x.Kind != "brew" && x.Kind != "cask") || filepath.Base(x.Name) == "heron" {
			continue
		}
		listed := false
		for _, y := range es {
			if sameApp(x, y) {
				listed = true
				break
			}
		}
		if !listed {
			out = append(out, landStep{kind: "uninstall", entry: manifest.Entry{Kind: x.Kind, Name: x.Name, Service: x.Service}})
		}
	}
	return out, nil
}

// planLand works out every change: apps to install, Homebrew apps not in the profile to
// uninstall, and saved settings that differ from this Mac's.
func planLand(p config.Paths, dir, bin string, es []manifest.Entry, trusted brew.Trust, se *settings.Engine) (landPlan, error) {
	var plan landPlan
	apps, err := scan.Apps(runner, bin, p.State)
	if err != nil {
		return plan, err
	}
	items, err := status.Plan(runner, bin, es, trusted, apps)
	if err != nil {
		return plan, err
	}
	installs := toInstall(items)
	for _, it := range items {
		if it.Status == "installed outside Homebrew" {
			plan.outside = append(plan.outside, it.Name)
		}
	}
	dump, err := runner.Run(bin, "bundle", "dump", "--file=-")
	if err != nil {
		return plan, err
	}
	uninstalls, err := toUninstall(dump, es)
	if err != nil {
		return plan, err
	}
	all, err := recipes.Load(dir)
	if err != nil {
		return plan, err
	}
	var restores []landStep
	for _, r := range all {
		id := filepath.Base(r.Cask)
		if st, err := os.Stat(filepath.Join(dir, "settings", id)); err != nil || !st.IsDir() {
			continue
		}
		// Settings come with the profile's apps, or on their own for what no app line
		// installs, such as Zsh.
		listed := r.System || r.CustomNoCask
		for _, x := range es {
			listed = listed || r.Covers(x.Kind, x.Name)
		}
		if !listed {
			continue
		}
		installing := false
		for _, s := range installs {
			installing = installing || r.Covers(s.entry.Kind, s.entry.Name)
		}
		if installing {
			restores = append(restores, landStep{kind: "settings", recipe: r, note: "after installing", pending: true})
			continue
		}
		if !se.Installed(r) {
			continue
		}
		rp, err := se.PlanRestore(r)
		if err != nil {
			return plan, fmt.Errorf("%s settings: %w", id, err)
		}
		if len(rp.Actions) == 0 {
			continue
		}
		var touched []string
		for _, a := range rp.Actions {
			d, _, _ := strings.Cut(a.Description, " (")
			touched = append(touched, d)
		}
		restores = append(restores, landStep{kind: "settings", recipe: r, note: strings.Join(touched, ", ")})
	}
	plan.steps = append(append(append(plan.steps, installs...), restores...), uninstalls...)
	return plan, nil
}

// chooseLand shows the plan as a picker. Installs and settings start ticked; uninstalls
// start unticked, so nothing is removed unless chosen.
func chooseLand(profile string, plan landPlan) ([]landStep, bool, error) {
	rows := make([]tui.Choice, len(plan.steps))
	for i, s := range plan.steps {
		rows[i] = tui.Choice{Text: s.String(), Selected: s.kind != "uninstall"}
	}
	picked, ok, err := tui.Pick(fmt.Sprintf("Land profile %s on this Mac. Space toggles, Enter applies, q quits. Uninstalls start unticked.", profile), rows)
	if err != nil || !ok {
		return nil, ok, err
	}
	var out []landStep
	for i, c := range picked {
		if c.Selected {
			out = append(out, plan.steps[i])
		}
	}
	return out, true, nil
}

// install installs entries with Homebrew, offering to trust third-party taps first.
func install(bin string, install, all []manifest.Entry, trusted brew.Trust) error {
	install = brew.WithTaps(install, all)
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
	if len(names) == 0 {
		return nil
	}
	fmt.Printf("%s %s\n", ui.Warn(fmt.Sprintf("Installing (%d):", len(names))), strings.Join(names, ", "))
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
	return nil
}

// restore writes a profile's saved settings for one app into this Mac, with a backup.
func restore(se *settings.Engine, state string, r recipes.Recipe) error {
	id := filepath.Base(r.Cask)
	if r.QuitFirst {
		running, err := se.Running(r)
		if err != nil {
			return fmt.Errorf("%s: can't check whether it is running: %w", id, err)
		}
		if running {
			return fmt.Errorf("%s is running; quit it and run heron land again", r.Name)
		}
	}
	rp, err := se.PlanRestore(r)
	if err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	if len(rp.Actions) == 0 {
		fmt.Println(ui.Dim(id + ": settings already match"))
		return nil
	}
	backup, err := se.ApplyRestore(r, state, rp, func(string) {})
	if err != nil {
		return fmt.Errorf("%s: restore failed (backup %s): %w", id, backup, err)
	}
	keys, files := 0, 0
	for _, a := range rp.Actions {
		keys += a.Keys
		if a.Target != "" {
			files++
		}
	}
	fmt.Println(ui.OK(fmt.Sprintf("✓ %s settings restored: %s, %s", id, plural(keys, "setting", "settings"), plural(files, "file", "files"))) + ui.Dim(" · backup "+backup))
	return nil
}

// landArgs checks that exactly one profile is named, and names the profiles there are.
func landArgs(engine *syncengine.Engine, args []string) error {
	if len(args) == 1 {
		return engine.HasProfile(args[0])
	}
	profiles, _ := engine.Profiles()
	var names []string
	for _, pr := range profiles {
		names = append(names, pr.Name)
	}
	if len(names) == 0 {
		return fmt.Errorf("name the profile to land, such as heron land default. There are no profiles yet; make one with heron scout")
	}
	return fmt.Errorf("name one profile to land, such as heron land %s. Profiles: %s", names[0], strings.Join(names, ", "))
}

func landCommand(root *cobra.Command, p config.Paths) {
	var all, pick, dry bool
	c := &cobra.Command{
		Use:   "land <profile>",
		Short: "Make this Mac match a profile: install, uninstall and restore settings",
		Long: "Compare this Mac with a profile and change this Mac to match it: install the profile's apps,\n" +
			"uninstall Homebrew apps the profile doesn't list, and restore its saved settings, with backups.\n" +
			"By default heron lists every change to choose from (--pick); uninstalls start unticked.\n" +
			"--all makes every change, and asks before uninstalling anything.",
		Example: "  heron land default        # choose what to change\n  heron land vm --all       # make every change\n  heron land vm --dry-run   # only list the changes",
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			engine, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
			if err != nil {
				return err
			}
			if err = landArgs(engine, args); err != nil {
				return err
			}
			if all && pick {
				return fmt.Errorf("use --all or --pick, not both")
			}
			name := args[0]
			dir, err := engine.Checkout(name, false)
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			es, err := entriesAt(p, dir)
			if err != nil {
				return err
			}
			bin, err := brew.Find()
			if err != nil {
				return err
			}
			if !dry {
				d, err := brew.Ensure(runner, p.State)
				if err != nil {
					return err
				}
				bin = d.Brew
			}
			trusted := brew.LoadTrust(runner, bin)
			se, err := makeSettingsEngine(dir)
			if err != nil {
				return err
			}
			_ = se.LoadInstalled(bin)
			fmt.Println(ui.Dim("Comparing this Mac with profile " + name + "…"))
			plan, err := planLand(p, dir, bin, es, trusted, se)
			if err != nil {
				return err
			}
			for _, o := range plan.outside {
				fmt.Println(ui.Dim(o + " is installed outside Homebrew; heron leaves it as it is (heron adopt " + o + " hands it to Homebrew)."))
			}
			if len(plan.steps) == 0 {
				fmt.Println(ui.OK("✓ This Mac already matches profile " + name + "."))
				if dry {
					return nil
				}
				return engine.SetLanded(name)
			}
			chosen := plan.steps
			switch {
			case dry:
				fmt.Printf("Landing profile %s would change:\n", name)
				for _, s := range plan.steps {
					fmt.Println("  " + landColor(s))
				}
				return nil
			case all:
				if n := plan.count("uninstall"); n > 0 {
					fmt.Printf("%s not in profile %s would be uninstalled:\n", plural(n, "app", "apps"), name)
					for _, s := range plan.steps {
						if s.kind == "uninstall" {
							fmt.Println("  " + landColor(s))
						}
					}
					if !brew.Confirm("Uninstall them?") {
						chosen = nil
						for _, s := range plan.steps {
							if s.kind != "uninstall" {
								chosen = append(chosen, s)
							}
						}
					}
				}
			case !interactive():
				return fmt.Errorf("profile %s needs %s; choose in a terminal, or run heron land %s --all", name, plural(len(plan.steps), "change", "changes"), name)
			default:
				var ok bool
				if chosen, ok, err = chooseLand(name, plan); err != nil {
					return err
				}
				if !ok {
					fmt.Println(ui.Dim("Nothing changed."))
					return nil
				}
			}
			var installs []manifest.Entry
			var failed []string
			for _, s := range chosen {
				if s.kind == "install" {
					installs = append(installs, s.entry)
				}
			}
			if len(installs) > 0 {
				if err := install(bin, installs, es, trusted); err != nil {
					failed = append(failed, "install: "+err.Error())
				}
				_ = se.LoadInstalled(bin)
			}
			for _, s := range chosen {
				if s.kind != "uninstall" {
					continue
				}
				if err := brew.Uninstall(runner, bin, s.entry); err != nil {
					failed = append(failed, s.entry.Name+": "+err.Error())
					continue
				}
				fmt.Println(ui.OK("✓ Uninstalled " + s.entry.Kind + " " + s.entry.Name))
			}
			for _, s := range chosen {
				if s.kind != "settings" {
					continue
				}
				if s.pending && !se.Installed(s.recipe) {
					failed = append(failed, filepath.Base(s.recipe.Cask)+": not installed, settings not restored")
					continue
				}
				if err := restore(se, p.State, s.recipe); err != nil {
					failed = append(failed, err.Error())
				}
			}
			if len(failed) > 0 {
				return fmt.Errorf("some changes didn't work:\n  %s", strings.Join(failed, "\n  "))
			}
			fmt.Println(ui.OK("✓ Landed profile " + name + "."))
			return engine.SetLanded(name)
		},
	}
	c.Flags().BoolVar(&all, "all", false, "Make every change without choosing (asks before uninstalling)")
	c.Flags().BoolVar(&pick, "pick", false, "Choose the changes (the default)")
	c.Flags().BoolVar(&dry, "dry-run", false, "List the changes without making them")
	root.AddCommand(c)
}

func landColor(s landStep) string {
	switch s.kind {
	case "install":
		return ui.OK(s.String())
	case "uninstall":
		return ui.Bad(s.String())
	}
	return ui.Warn(s.String())
}
