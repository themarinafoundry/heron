package main

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/ui"
)

// findBrew and installBrew are replaced in tests.
var (
	findBrew    = brew.Find
	installBrew = func() (string, error) { return brew.Install(runner) }
)

var errNoBrew = errors.New("heron needs Homebrew to install apps. Install it from https://brew.sh, then run heron again")

// noBrewCheck lists commands that run without Homebrew: help and shell completion, and
// doctor, which reports on Homebrew and offers to install it itself.
var noBrewCheck = map[string]bool{"help": true, "completion": true, "__complete": true, "__completeNoDesc": true, "doctor": true}

// needBrew runs before every command. On a Mac without Homebrew, which is how heron finds
// a new Mac, it offers to install Homebrew; once brew is there it only looks for the file.
func needBrew(cmd *cobra.Command, _ []string) error {
	for c := cmd; c != nil; c = c.Parent() {
		if noBrewCheck[c.Name()] {
			return nil
		}
	}
	if _, e := findBrew(); e == nil {
		return nil
	}
	fmt.Println(ui.Warn("Homebrew isn't installed on this Mac. heron installs apps with it."))
	if !interactive() {
		return errNoBrew
	}
	fmt.Println(ui.Dim("Homebrew's installer (https://brew.sh) asks for your Mac password and may install Apple's Command Line Tools."))
	if !brew.Confirm("Install Homebrew now?") {
		return errNoBrew
	}
	p, e := installBrew()
	if e != nil {
		return e
	}
	fmt.Println(ui.OK("✓ Homebrew is installed at " + p + "."))
	if _, e := exec.LookPath("brew"); e != nil {
		fmt.Println(ui.Dim("heron finds brew on its own. To use brew in new Terminal windows, run:"))
		fmt.Printf("  echo 'eval \"$(%s shellenv)\"' >> ~/.zprofile\n", p)
	}
	return nil
}
