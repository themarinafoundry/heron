package brew

import (
	"fmt"
	"os/exec"
	"strings"
)

// lookPath is replaced in tests.
var lookPath = exec.LookPath

// Tool finds a command and, when it is missing or does not run, offers to install its
// Homebrew formula. why is printed first, so the user knows what the command is for.
func Tool(r Runner, command, formula, why string) error {
	if p, err := lookPath(command); err == nil {
		// macOS ships /usr/bin/git as a stub that fails until the Command Line Tools are installed.
		if _, err = r.Run(p, "--version"); err == nil {
			return nil
		}
	}
	fmt.Printf("%s is not installed. %s\n", command, why)
	if !Confirm(fmt.Sprintf("Install it with brew install %s?", formula)) {
		return fmt.Errorf("%s is required: brew install %s", command, formula)
	}
	bin, err := Find()
	if err != nil {
		return fmt.Errorf("Homebrew is required to install %s; run heron doctor", command)
	}
	if err = r.Interactive(bin, "install", formula); err != nil {
		return err
	}
	if _, err = lookPath(command); err != nil {
		return fmt.Errorf("%s was installed but is not on your PATH; open a new terminal and try again", command)
	}
	return nil
}

// GitHubSignIn makes sure the GitHub CLI is signed in and, when setupGit is set, offers to
// let it answer Git's sign-in for github.com, so heron's later pushes and fetches work too.
func GitHubSignIn(r Runner, setupGit bool) error {
	if _, err := r.Run("gh", "auth", "status"); err != nil {
		fmt.Println("Sign in to GitHub so heron can reach your private repository.")
		if !Confirm("Run gh auth login now?") {
			return fmt.Errorf("GitHub sign-in is required: gh auth login")
		}
		if err = r.Interactive("gh", "auth", "login"); err != nil {
			return err
		}
	}
	if !setupGit {
		return nil
	}
	helpers, _ := r.Run("git", "config", "--global", "--get-all", "credential.https://github.com.helper")
	if strings.Contains(string(helpers), "gh auth git-credential") {
		return nil
	}
	fmt.Println("Git needs to sign in to GitHub to fetch and push over HTTPS.")
	if !Confirm("Let the GitHub CLI handle that (gh auth setup-git)?") {
		fmt.Println("Skipped. Pushes may fail until Git can sign in to GitHub.")
		return nil
	}
	return r.Interactive("gh", "auth", "setup-git")
}

// GitHubHTTPS reports whether a remote URL is an HTTPS GitHub URL. SSH remotes use the
// user's own SSH keys and need nothing from the GitHub CLI.
func GitHubHTTPS(url string) bool {
	return strings.HasPrefix(strings.ToLower(url), "https://github.com/")
}
