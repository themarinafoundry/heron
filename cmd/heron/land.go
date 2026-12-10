package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	"github.com/themarinafoundry/heron/internal/manifest"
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

// profileEntries is entries(p) for another profile: its app list and this Mac's machine
// list in it, filtered by this Mac's tags. other is false when name is the profile this
// Mac already uses (or empty), whose folder is read as usual.
func profileEntries(p config.Paths, name string) (es []manifest.Entry, other bool, err error) {
	if name == "" {
		es, err = entries(p)
		return es, false, err
	}
	e, err := syncengine.New(p, runner, io.Discard, strings.NewReader(""))
	if err != nil {
		return nil, false, err
	}
	if name == e.Profile() {
		es, err = entries(p)
		return es, false, err
	}
	machine := strings.TrimSuffix(filepath.Base(p.Machine()), ".txt")
	apps, local, err := e.ProfileLists(name, machine)
	if err != nil {
		return nil, false, err
	}
	a, err := manifest.Parse(strings.NewReader(strings.Join(apps, "\n")), "profile "+name)
	if err != nil {
		return nil, false, err
	}
	b, err := manifest.Parse(strings.NewReader(strings.Join(local, "\n")), "profile "+name+" machines/"+machine+".txt")
	if err != nil {
		return nil, false, err
	}
	tags, err := config.Lines(filepath.Join(p.State, "tags"))
	if err != nil {
		return nil, false, err
	}
	return manifest.Effective(append(a, b...), tags), true, nil
}

// pickEntries returns the list entries the names refer to. A name matches an entry's full
// name (mongodb/brew/mongodb-community), its last part (mongodb-community) or, for App
// Store apps, the app name, ignoring case.
func pickEntries(es []manifest.Entry, names []string) ([]manifest.Entry, error) {
	var out []manifest.Entry
	var unknown []string
	seen := map[int]bool{}
	for _, n := range names {
		found := false
		for i, x := range es {
			if strings.EqualFold(x.Name, n) || (x.Kind != "tap" && strings.EqualFold(path.Base(x.Name), n)) || (x.AppName != "" && strings.EqualFold(x.AppName, n)) {
				found = true
				if !seen[i] {
					seen[i] = true
					out = append(out, x)
				}
			}
		}
		if !found {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("not in your app list: %s\nAdd apps in heron: run heron, then press Space on the app", strings.Join(unknown, ", "))
	}
	return out, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// landChoice is one row of the land picker.
type landChoice struct {
	entry manifest.Entry
	note  string
}

// toInstall turns status results into what land can install: entries that are missing
// (or blocked by an untrusted tap) and kinds heron cannot check, which Homebrew skips
// when they are already there. Taps on their own are included only when not tapped yet;
// the taps that chosen apps need are added back by brew.WithTaps.
func toInstall(items []status.Item) []landChoice {
	var out []landChoice
	for _, it := range items {
		switch {
		case it.Kind == "tap":
			if it.Status != "trusted" {
				out = append(out, landChoice{entry: it.Entry, note: "tap"})
			}
		case it.Status == "missing":
			out = append(out, landChoice{entry: it.Entry})
		case strings.HasPrefix(it.Status, "blocked"):
			out = append(out, landChoice{entry: it.Entry, note: "tap not trusted yet"})
		case it.Status == "unknown":
			out = append(out, landChoice{entry: it.Entry, note: "not checked; Homebrew skips it if installed"})
		}
	}
	return out
}

func (c landChoice) String() string {
	s := c.entry.Kind + " " + c.entry.Name
	if c.entry.AppName != "" {
		s += " (" + c.entry.AppName + ")"
	}
	if c.note != "" {
		s += "  · " + c.note
	}
	return s
}

// chooseInstall shows the picker. Everything starts selected; standalone taps are left
// out of the picker because the apps that need them bring them along.
func chooseInstall(choices []landChoice) ([]manifest.Entry, bool, error) {
	var rows []tui.Choice
	var idx []int
	for i, c := range choices {
		if c.entry.Kind == "tap" {
			continue
		}
		rows = append(rows, tui.Choice{Text: c.String(), Selected: true})
		idx = append(idx, i)
	}
	if len(rows) == 0 {
		return nil, true, nil
	}
	picked, ok, err := tui.Pick(fmt.Sprintf("Choose what to install (%d). Space toggles, Enter installs, q quits.", len(rows)), rows)
	if err != nil || !ok {
		return nil, ok, err
	}
	var out []manifest.Entry
	for i, c := range picked {
		if c.Selected {
			out = append(out, choices[idx[i]].entry)
		}
	}
	return out, true, nil
}

// savedSettings returns the settings ids of entries that have a captured snapshot.
func savedSettings(p config.Paths, es []manifest.Entry) []string {
	all, err := recipes.Load(p.Config)
	if err != nil {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for _, x := range es {
		for _, r := range all {
			if !r.Covers(x.Kind, x.Name) {
				continue
			}
			if st, err := os.Stat(filepath.Join(p.Config, "settings", filepath.Base(r.Cask))); err == nil && st.IsDir() && !seen[r.Cask] {
				seen[r.Cask] = true
				ids = append(ids, r.Cask)
			}
			break
		}
	}
	return ids
}

// offerRestore runs heron restore for the apps that have saved settings. restore shows
// what would change and asks y/N for each app, so this asks nothing itself.
func offerRestore(cmd *cobra.Command, p config.Paths, es []manifest.Entry) {
	ids := savedSettings(p, es)
	if len(ids) == 0 {
		return
	}
	fmt.Println()
	fmt.Println(ui.Warn("Saved settings found for:"), strings.Join(ids, ", "))
	c, _, err := cmd.Root().Find([]string{"restore"})
	if err != nil || c == nil || c.RunE == nil {
		fmt.Println(ui.Dim("Restore them with: heron restore " + strings.Join(ids, " ")))
		return
	}
	if err := c.RunE(c, ids); err != nil {
		fmt.Println(ui.Bad("Restore: " + err.Error()))
		fmt.Println(ui.Dim("Try again later with: heron restore " + strings.Join(ids, " ")))
	}
}

func uninstallCommand(root *cobra.Command, p config.Paths) {
	var yes, release, keep bool
	c := &cobra.Command{
		Use:   "uninstall <app>...",
		Short: "Uninstall apps that are in the list from this Mac",
		Long: "Uninstall apps from this Mac with Homebrew. Casks are removed without --zap, so the app's own\n" +
			"preferences stay. heron then asks whether to also remove them from heron.txt so heron land does\n" +
			"not install them again. Captured settings stay in the repository.",
		Example: "  heron uninstall ghostty\n  heron uninstall redis --release   # also remove it from heron.txt",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if release && keep {
				return fmt.Errorf("use --release or --keep, not both")
			}
			es, err := entries(p)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			bin, err := brew.Find()
			if err != nil {
				return err
			}
			chosen, err := pickEntries(es, args)
			if err != nil {
				// A home-screen app need not be in heron.txt. Only Homebrew's
				// own installed list may supply extra uninstall targets.
				installed, loadErr := managedInstalledEntries(bin)
				if loadErr != nil {
					return loadErr
				}
				for _, x := range installed {
					found := false
					for _, existing := range es {
						if existing.Kind == x.Kind && status.Same(existing.Name, x.Name) {
							found = true
							break
						}
					}
					if !found {
						es = append(es, x)
					}
				}
				chosen, err = pickEntries(es, args)
				if err != nil {
					return err
				}
			}
			var can []manifest.Entry
			for _, x := range chosen {
				if hint := brew.UninstallHint(x); hint != "" {
					fmt.Println(ui.Warn(x.Kind+" "+x.Name+":"), hint)
					continue
				}
				can = append(can, x)
			}
			if len(can) > 0 {
				fmt.Println(ui.Warn("To uninstall:"))
				for _, x := range can {
					fmt.Println("  " + ui.Name(x.Kind+" "+x.Name))
				}
				if !yes && !brew.Confirm("Uninstall these from this Mac?") {
					return nil
				}
				var failed []string
				for _, x := range can {
					if err := brew.Uninstall(runner, bin, x); err != nil {
						fmt.Println(ui.Bad("✗ "+x.Kind+" "+x.Name+": ") + err.Error())
						failed = append(failed, x.Name)
						continue
					}
					fmt.Println(ui.OK("✓ Uninstalled " + x.Kind + " " + x.Name))
				}
				if len(failed) > 0 {
					return fmt.Errorf("could not uninstall: %s", strings.Join(failed, ", "))
				}
			}
			drop := release
			if !release && !keep && !yes {
				drop = brew.Confirm("Also remove them from heron.txt so heron land doesn't install them again?")
			}
			if !drop {
				fmt.Println(ui.Dim("They stay in your list. Remove them in heron: run heron, then press Space on the app"))
				return nil
			}
			for _, x := range chosen {
				if err := manifest.Remove(p.Manifest(), x.Name, x.Kind); err != nil {
					if err := manifest.Remove(p.Machine(), x.Name, x.Kind); err != nil {
						fmt.Println(ui.Warn(x.Name+":"), err)
						continue
					}
				}
				fmt.Println(ui.OK("✓ Removed " + x.Kind + " " + x.Name + " from the list"))
			}
			return autoSync(cmd, p, "remove")
		},
	}
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Uninstall without asking (keeps the list unless --release)")
	c.Flags().BoolVar(&release, "release", false, "Also remove the apps from heron.txt")
	c.Flags().BoolVar(&keep, "keep", false, "Keep the apps in heron.txt without asking")
	root.AddCommand(c)
}

// offerDiscardSecrets shows the secret lines that keep r's files from being saved and
// asks whether to save those files without them. The user's own files are not changed.
func offerDiscardSecrets(e *settings.Engine, r recipes.Recipe, dry bool) error {
	secrets, err := e.FileSecrets(r)
	if err != nil || len(secrets) == 0 {
		return err
	}
	var sources []string
	for i, s := range secrets {
		if i == 0 || s.Source != secrets[i-1].Source {
			sources = append(sources, s.Source)
			fmt.Println(ui.Warn(s.Source + " holds secrets heron never syncs:"))
		}
		fmt.Printf("  line %d: %s  %s\n", s.Line, s.Masked, ui.Dim("("+s.Rule+")"))
	}
	if dry || !interactive() {
		fmt.Println(ui.Dim("Run heron capture " + filepath.Base(r.Cask) + " in a terminal to save the rest of the file without these lines."))
		return nil
	}
	fmt.Println(ui.Dim("heron can save the file with each of these lines replaced by a comment. Your own file stays as it is,"))
	fmt.Println(ui.Dim("and heron restore puts each Mac's own lines back where the comments are."))
	if !brew.Confirm("Save " + strings.Join(sources, ", ") + " without these lines?") {
		return nil
	}
	return e.DiscardSecrets(r, sources)
}
