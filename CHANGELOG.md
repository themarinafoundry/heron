# Changelog

All notable changes to heron are listed here. Versions follow [Semantic Versioning](https://semver.org); before 1.0, a minor version can include breaking changes, and they are marked **Breaking**.

Each section below becomes the notes of its [GitHub release](https://github.com/themarinafoundry/heron/releases).

## [Unreleased]

## [0.3.2] - 2026-12-14

### Added

- heron offers to install Homebrew the first time it runs on a Mac without it, before any command. If you say no, or heron isn't running in a terminal, it stops and points to https://brew.sh. Help and `heron doctor` still run without Homebrew.

### Changed

- **Breaking:** `heron import` takes the profile name first, like `heron export`: `heron import <profile> <file>`. The old order stops with an error that shows the command the new way.
- `heron export` and `heron import` take a folder as well as a file: `heron export default ~/Desktop` writes `~/Desktop/default.json`, and `heron import default ~/Desktop` reads it.

## [0.3.1] - 2026-12-11

### Added

- Zsh's settings include Powerlevel10k's `~/.p10k.zsh`, so the prompt looks the same on every Mac. heron saves it without its comment lines: they are p10k's documentation, and their example accounts and addresses would otherwise stop the save as secrets. The prompt is the same, and every line heron keeps is still checked for secrets.

### Fixed

- `heron land` no longer offers to restore an app's preferences, such as Rex's, when they already match. Before, it counted every saved preference as a change, so it offered to restore them on every run.
- `heron land` no longer offers to uninstall a tool that the profile's own entries need: Node for `npm` packages, Go for `go`, Rust for `cargo`, uv for `uv`, mas for App Store apps and Visual Studio Code for its extensions.

## [0.3.0] - 2026-12-11

### Changed

- **Breaking:** heron has four commands, each with one job. Run `heron` on its own to see them.
  - `heron scout` is the screen plain `heron` used to open. It only edits profile files. Space on an app adds it to the profile with this Mac's settings, replacing settings the profile had, or removes it with its settings. An app whose settings differ from the profile's says "settings differ": Enter shows the differences and `u` saves this Mac's settings into the profile. Quitting asks before saving. Nothing is installed or uninstalled, and nothing goes to GitHub.
  - `heron land <profile>` makes this Mac match a profile. It installs the profile's apps, uninstalls Homebrew apps the profile doesn't list, and restores its saved settings, with backups. It lists every change to choose from (`--pick`, the default). Uninstalls start unticked. `--all` makes every change and asks before uninstalling. A missing or unknown profile name is an error that lists the profiles.
  - `heron push` sends the profile files to GitHub. It lists what it overwrites there and asks first. If another Mac pushed changes meanwhile, it lists them and keeps them; where both Macs changed the same file, this Mac's version wins. It never force-pushes.
  - `heron pull` lists GitHub's changes and asks before updating this Mac's profile files. Where both changed the same file, it asks which version to keep. It installs nothing; `heron land` does.
  - The first `heron push` or `heron pull` connects the Mac to GitHub: create a private repository or connect an existing one.
- **Breaking:** each profile lives only in `profiles/<name>.json`. The working copy of one profile in `~/.config/heron` (`heron.txt`, `settings/`) is gone. The first command after upgrading moves it into its profile file once, and keeps a backup in `~/.local/state/heron/backups/folder-<time>/`. A Mac no longer "uses" a profile; `heron profile` marks with ● the one last landed on this Mac.
- **Breaking:** `heron export <profile> <file>` and `heron import <file> <profile>` name the profile. Import only saves the profile; land it to apply it.
- `heron profile create <name>` makes an empty profile; `--from <profile>` picks apps from another one.

### Removed

- **Breaking:** `heron sync` (and `fly`) with its screen and its `init`, `status`, `review`, `check` and `schedule` commands, `heron profile use`, `capture`, `restore`, `diff`, `uninstall`, `survey`, `hunt`, `drift`, `settings` and `settings add`/`remove`. Use `scout`, `land`, `push` and `pull` instead. A scheduled sync check from `heron sync schedule` stops working; remove it with `launchctl bootout gui/$(id -u)/dev.heron.sync` and delete `~/Library/LaunchAgents/dev.heron.sync.plist`.

## [0.2.6] - 2026-12-10

### Changed

- **Breaking:** when a settings file such as `~/.zshrc` holds a key, token or password, `heron capture` (and Push in `heron sync`, which captures first) now stops with an error. It lists the file, line and kind of secret, with the value hidden, and saves nothing. Move those lines to a file heron doesn't sync, such as `~/.zshrc.local`, source it from the original, and capture again. The earlier option to save the file without those lines is gone, and so are its `# heron: secret left out` comments.

### Fixed

- Capturing on a Mac that doesn't have a settings file no longer deletes the copy another Mac saved. Before, a new Mac without `~/.zshrc` could wipe Zsh's settings from the profile. A saved file is now removed only when this Mac has it and every part of it is excluded.
- Marking `zsh (settings only)` on the `heron` main screen on a Mac with no `~/.zshrc` now fails with "this Mac has no Zsh settings to save" instead of saving an empty copy.

- Settings such as `~/.zshrc` now reach a Mac that hasn't restored its profile yet. In `heron sync`, `l` Pull always asks "Install missing apps and restore settings on this Mac?", even when GitHub has nothing new; before, the question only appeared when new commits arrived, and settings-only items such as Zsh were never restored. `heron profile use` asks the same question after switching. Restore still shows each change and asks y/N per app, and backs up what it replaces.

## [0.2.5] - 2026-12-10

### Added

- The `heron` main screen lists settings-only items, such as Zsh, which comes with macOS, as `zsh (settings only)`: green when the profile carries its saved settings, yellow when it doesn't. Marking and saving adds or removes those settings for that profile. For the profile this Mac uses they are read from this Mac; for others they are copied from a profile that has them.

### Changed

- **Breaking:** `heron catch` (`heron add`) and `heron release` (`heron remove`) are gone. Add and remove apps in `heron` with Space.
- `heron sync` and the `heron` main screen show a circular loader on its own, with no text or progress bar, while they work. In `heron sync` the commit counts appear once it has loaded.

## [0.2.4] - 2026-12-10

### Changed

- **Breaking:** `heron` opens a new main screen. Profiles are on the left, with the one this Mac uses in green. Every app on this Mac is on the right, compared with the selected profile: green `[x]` is in the profile, yellow `[ ]` is not, red is in the profile but not installed here. Space marks an app to add (`[+]`) or remove (`[-]`); nothing changes until you quit, when heron asks whether to save. Saving writes the changes, then commits and pushes once. A spinner with a progress bar shows while it loads.
- **Breaking:** `heron sync` (also `heron fly`) opens a sync screen: what differs between this Mac and GitHub, lines only on this Mac in green (`+`) and lines only on GitHub in red (`-`). `p` pushes (saving app settings first), `l` pulls and then offers to install new apps and restore settings. The first time, it connects to GitHub from the same screen. Without a terminal, `heron sync` works as before.
- **Breaking:** the default profile moves from `heron.json` to `profiles/default.json`, next to the other profiles. heron moves it the first time it commits. Update heron on every Mac before syncing: older versions can't find the moved file.
- Help shows only `heron`, `import`, `export`, `profile create`, `profile delete`, `profile use` and `sync`. The other commands still work, for scripts and for the screens that use them, but are hidden.
- Every screen uses the same keys to leave: `q` quits, `Esc` goes back.

### Added

- When a settings file such as `~/.zshrc` holds a key, token or password, `heron capture` lists those lines with their values hidden and offers to save the file without them. Each one is replaced by a comment such as `# heron: secret left out (ANTHROPIC_API_KEY)`; your own file isn't changed. `heron restore` puts each Mac's own secret lines back where the comments are, and leaves the comment where a Mac doesn't have that secret. The choice is saved, so heron asks once per file. Files with a private key block are never saved.

### Fixed

- When another Mac pushed first, `heron sync` now says so and tells you to run `heron sync review`, instead of only reporting a commit as not pushed. If the incoming commits change nothing on this Mac, review says that accepting just joins the two histories, and after accepting it says when it has pushed.
- `heron capture` now says when it leaves out a whole file because it contains a secret, such as an API key in `~/.zshrc`, and how to keep that line out of synced files. Before, the file was skipped without a word.

## [0.2.3] - 2026-12-10

### Added

- **Profiles**: separate app lists and settings for different machines, such as a full Mac and a VM that needs only a few tools. Each profile is its own heron file: the default is `heron.json`, others are `profiles/<name>.json`, synced and exported like everything else.
  - `heron profile` lists them and marks the one this Mac uses.
  - `heron profile create vm` makes one by picking apps from your list (Space to pick, Enter to confirm), and brings their settings along. `--all` starts from everything; `--from` picks from another profile.
  - `heron profile use vm` switches this Mac. It saves the current profile first, then rebuilds `~/.config/heron/` from the new one and backs up what it replaces. Then run `heron land` and `heron restore`.
  - `heron sync init --clone <url> --profile vm` sets a new machine straight onto a profile.
  - `heron export --profile vm <file>` exports a profile this Mac doesn't use; `heron import <file> --profile vm` saves a file as a profile without applying it here.
  - `heron profile delete vm` removes a profile.
  - Profiles are independent: changing one doesn't change the others. `heron sync review` lists changes to other profiles as LOW, and merges every profile file by file.
- `heron land ghostty zed` installs just the named apps (and the taps they come from). Names match the full name, the part after the last `/`, or an App Store app's name.
- `heron land --profile vm` installs from another profile's list without switching this Mac to it. Settings still restore from the profile this Mac uses; heron says how to switch to restore the other profile's settings.
- After installing, `heron land` offers to restore the saved settings of the apps it installed. It shows what would change and asks for each app.
- `heron uninstall <app>...` uninstalls apps in your list from this Mac, after asking. Casks are removed without `--zap`, so the app's own files stay; `+service` formulae are stopped first; taps are untapped. For App Store apps, VS Code extensions and npm, Cargo, uv and Go tools, heron says the command to use instead. It then asks whether to take the apps off `heron.txt` too (`--release` does that without asking, `--keep` keeps them). Captured settings stay in the repository.
- `u` in the terminal interface's Homebrew tab uninstalls the selected (or highlighted) installed apps, after asking.

### Changed

- `heron land` lets you choose what to install. It lists the apps that aren't installed yet, all picked, and installs what you leave picked when you press Enter (Esc installs nothing). `heron land --all` installs everything without asking; use it in scripts, where there's no terminal to choose in.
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

[Unreleased]: https://github.com/themarinafoundry/heron/compare/v0.3.2...HEAD
[0.3.2]: https://github.com/themarinafoundry/heron/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/themarinafoundry/heron/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/themarinafoundry/heron/compare/v0.2.6...v0.3.0
[0.2.6]: https://github.com/themarinafoundry/heron/compare/v0.2.5...v0.2.6
[0.2.5]: https://github.com/themarinafoundry/heron/compare/v0.2.4...v0.2.5
[0.2.4]: https://github.com/themarinafoundry/heron/compare/v0.2.3...v0.2.4
[0.2.3]: https://github.com/themarinafoundry/heron/compare/v0.2.2...v0.2.3
[0.2.2]: https://github.com/themarinafoundry/heron/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/themarinafoundry/heron/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/themarinafoundry/heron/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/themarinafoundry/heron/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/themarinafoundry/heron/releases/tag/v0.1.0
