# Changelog

All notable changes to heron are listed here. Versions follow [Semantic Versioning](https://semver.org); before 1.0, a minor version can include breaking changes, and they are marked **Breaking**.

Each section below becomes the notes of its [GitHub release](https://github.com/themarinafoundry/heron/releases).

## [Unreleased]

## [0.2.3] - 2026-12-10

### Changed

- `heron land` no longer stops when a third-party tap isn't trusted on this Mac. It lists each untrusted tap with what needs it and a link to its source, and asks about each one: `y` trusts it, `n` skips it, `a` trusts all the rest, `q` stops asking. It runs `brew trust --tap` for the ones you accept, installs everything else, and lists what it left out. `heron land --dry-run` names the taps that still need trusting.
- `heron trust <tap>` shows the tap's source before asking.
- `heron land` shows progress: what it's checking, which apps it will install and how many are already there, then Homebrew's own download and install progress (`brew bundle --verbose`). Installing from the terminal interface shows Homebrew's progress too.
- Colour in the terminal: warnings in yellow, names in cyan, success in green, skipped items and `Error:` in red. Colour is off when output isn't a terminal or `NO_COLOR` is set.

## [0.2.2] - 2026-12-10

### Fixed

- Errors from Git, Homebrew and other commands now show what the command actually said, instead of only an exit code such as `clone: exit status 128`.
- When cloning, fetching or pushing fails, heron explains the usual causes: an SSH key GitHub doesn't accept, a host key not yet trusted, a private repository Git isn't signed in to, or no internet connection.

## [0.2.1] - 2026-12-10

### Fixed

- `heron sync` on its own now commits local changes before pushing, so it creates `heron.json` and converts a repository set up with 0.1.x. Before, the conversion only happened after a command that changes something, such as `capture` or `catch`. heron says when it converts, and `heron sync` now says when it has pushed.

## [0.2.0] - 2026-12-10

Git sync and `heron export` now use the same single file, `heron.json`.

### Changed

- **Breaking:** the sync repository now tracks only `heron.json` (and `.gitignore`), in exactly the format `heron export` writes. `~/.config/heron/` becomes this Mac's working copy: heron packs it into `heron.json` before every commit, and unpacks `heron.json` into it after `sync init --clone` and after you accept incoming changes. Keep editing `heron.txt`; `heron.json` is regenerated.
- Existing repositories are converted on the next sync, in one commit named "move to heron.json". Your files stay on disk. **Upgrade every Mac before it syncs again:** a Mac still on 0.1.x that pulls the converted repository has its copies of the old files removed (they remain in Git history).
- Incoming changes from another Mac are merged file by file instead of rebased:
  - Changes to different apps or files merge automatically.
  - `heron.txt`, `machines/*.txt` and `exclude.txt` merge line by line, so two Macs adding different apps no longer conflict.
  - The same settings file changed differently on both Macs is reported as a conflict that names the file, and nothing changes.
- `heron sync review` still shows changes file by file and grouped by risk, by comparing the files inside `heron.json`.

### Added

- Files that accepting incoming changes replaces or removes in `~/.config/heron/` are backed up to `~/.local/state/heron/backups/sync/<time>/`.

## [0.1.1] - 2026-12-10

### Added

- `heron export <file>` writes the app list, custom settings locations and captured settings to one JSON file, each settings file with the location it restores to. `heron import <file>` loads it on another Mac: it lists what changes, asks before applying, backs up what it replaces, and runs the same privacy checks as a sync. Use this to move your setup without Git.
- Built-in settings for **Antidote** (`.zsh_plugins.txt`) and **Zsh** (`.zshrc`). A `.zshrc` that exports a key or token is skipped whole; keep secrets in a file heron doesn't sync, such as `~/.zshrc.local`.
- App recipes can name a Homebrew formula (`formula = "antidote"`) or something macOS ships (`system = true`), not only a cask.
- `heron sync init` offers to install Git and the GitHub CLI with Homebrew, to sign in with `gh auth login`, and to set up Git sign-in for HTTPS with `gh auth setup-git`, asking before each step.

### Changed

- Shorter README that starts with the Homebrew install and the five steps: import, capture, sync, land, restore.
- `heron sync init`, `sync status` and `sync review` have descriptions in `--help`.

### Fixed

- `heron catch --help` printed an argument error instead of help; it now shows usage and examples.
- The Homebrew formula passed `-s -w` to the linker twice.

## [0.1.0] - 2026-12-09

First release.

### Added

- **App list.** `heron.txt` lists taps, formulae, casks, App Store apps and VS Code, Go, Cargo, npm and uv packages, one per line. `+settings` syncs an app's settings, `+service` starts a formula as a service, `@tag` limits an entry to tagged Macs, and `machines/<host>.txt` holds entries for one Mac.
- **Commands:** `hunt` (find installed apps), `catch` / `release` (add or remove an app), `survey` (preview), `land` (install), `import` (create the list from this Mac), `drift`, `adopt` and `reinstall` (bring apps installed by hand under Homebrew, with a prediction of whether adopting will work), `trust` (trust a third-party tap), `doctor`. Each themed command also answers to its plain name: `scan`, `add`, `remove`, `plan`, `apply`.
- **Homebrew checks.** heron checks that Homebrew is installed and current, and asks before installing or updating it. Third-party taps follow Homebrew's own trust list.
- **Settings.** `capture`, `diff` and `restore` for Ghostty, Orca, Rex, T3 Code, Yaak and Zed (verified), iTerm2 and Visual Studio Code (documented), and PyCharm (experimental). Restore merges into existing settings, keeps comments in JSON-with-comments files, writes through symlinks, refuses to run while an app that rewrites its settings is open, and backs up every file first.
- **Any app.** Add settings locations for apps without built-in support in `app-settings.toml` or with `heron settings add`.
- **Exclusions.** Press `x` on any setting to keep it out of sync; the choice follows you to every Mac.
- **Sync** through a private GitHub repository: `heron sync init --create`, `--clone` or `--remote`. Changes are committed and pushed automatically; incoming changes are grouped HIGH, MEDIUM or LOW and applied only after you accept them. `heron sync schedule` checks in the background and sends a notification.
- **Privacy.** A built-in policy blocks secrets, account and device identifiers and personal data, never reads places like `~/.ssh` or the keychain, and checks every commit again.
- **Terminal interface** with four tabs (Homebrew, Outside Homebrew, Settings, Sync) and arrow-key navigation.
- Install with Homebrew (`themarinafoundry/tap`), `make install`, or `go install`.

[Unreleased]: https://github.com/themarinafoundry/heron/compare/v0.2.3...HEAD
[0.2.3]: https://github.com/themarinafoundry/heron/compare/v0.2.2...v0.2.3
[0.2.2]: https://github.com/themarinafoundry/heron/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/themarinafoundry/heron/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/themarinafoundry/heron/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/themarinafoundry/heron/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/themarinafoundry/heron/releases/tag/v0.1.0
