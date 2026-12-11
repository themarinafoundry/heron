package main

import (
	"bufio"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
	syncengine "github.com/themarinafoundry/heron/internal/sync"
)

// pushPullCommands adds heron push and heron pull. Whichever runs first on a Mac connects
// it to GitHub.
func pushPullCommands(root *cobra.Command, p config.Paths) {
	run := func(cmd *cobra.Command, act func(*syncengine.Engine) error) error {
		e, err := syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin())
		if err != nil {
			return err
		}
		if err = act(e); !errors.Is(err, syncengine.ErrNotSetUp) {
			return err
		}
		if err = connect(cmd, e); err != nil {
			return err
		}
		if e, err = syncengine.New(p, runner, cmd.OutOrStdout(), cmd.InOrStdin()); err != nil {
			return err
		}
		return act(e)
	}
	root.AddCommand(&cobra.Command{
		Use:   "push",
		Short: "Send this Mac's profile files to GitHub",
		Long: "Send the profile files to your private GitHub repository. heron lists what changes on GitHub and\n" +
			"asks before overwriting anything. Changes another Mac pushed meanwhile are kept; where both Macs\n" +
			"changed the same file, this Mac's version wins. heron never force-pushes.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd, func(e *syncengine.Engine) error { return e.Push(false) })
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "pull",
		Short: "Get profile changes from GitHub",
		Long: "Bring GitHub's profile changes to this Mac's profile files. heron lists them and asks first.\n" +
			"Nothing is installed and no settings change; heron land <profile> does that.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd, func(e *syncengine.Engine) error { return e.Pull(false) })
		},
	})
}

// connect asks how to connect this Mac to GitHub: a new private repository, or an existing one.
func connect(cmd *cobra.Command, e *syncengine.Engine) error {
	out := cmd.OutOrStdout()
	in := bufio.NewReader(cmd.InOrStdin())
	ask := func(prompt string) string {
		fmt.Fprint(out, prompt)
		s, _ := in.ReadString('\n')
		return strings.TrimSpace(s)
	}
	fmt.Fprintln(out, "This Mac isn't connected to GitHub yet. heron keeps your profiles in a private repository.")
	fmt.Fprintln(out, "  c  create a new private repository (uses the GitHub CLI)")
	fmt.Fprintln(out, "  o  connect a repository you already have, such as one another Mac made")
	switch strings.ToLower(ask("Choose c or o: ")) {
	case "c":
		name := ask("Repository name [heron-config]: ")
		if name == "" {
			name = "heron-config"
		}
		if err := syncTools("", "", name); err != nil {
			return err
		}
		return e.Init("", "", name)
	case "o":
		url := ask("Repository URL: ")
		if url == "" {
			return fmt.Errorf("no repository URL given; nothing changed")
		}
		if err := syncTools(url, "", ""); err != nil {
			return err
		}
		return e.Init(url, "", "")
	}
	return fmt.Errorf("not connected; run heron push or heron pull again to connect")
}

// syncTools installs what connecting needs: git always, and the GitHub CLI, signed in, when
// creating the repository or using an HTTPS GitHub URL.
func syncTools(clone, remote, create string) error {
	if err := brew.Tool(runner, "git", "git", "heron uses Git to sync your profiles."); err != nil {
		return err
	}
	https := brew.GitHubHTTPS(clone) || brew.GitHubHTTPS(remote)
	if create == "" && !https {
		return nil
	}
	if err := brew.Tool(runner, "gh", "gh", "heron uses the GitHub CLI to create and sign in to your private repository."); err != nil {
		return err
	}
	if create != "" && !https {
		// gh repo create uses gh's own Git protocol for the new remote.
		protocol, _ := runner.Run("gh", "config", "get", "git_protocol", "-h", "github.com")
		https = strings.TrimSpace(string(protocol)) != "ssh"
	}
	return brew.GitHubSignIn(runner, https)
}
