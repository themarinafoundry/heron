<p align="center">
  <img src="design/icon/heron.svg" alt="heron" width="128" height="128">
</p>

<h1 align="center">heron</h1>

<p align="center">
  Set up a new Mac the way you like it: your apps, their settings, kept in sync across your Macs.
</p>

---

heron is a terminal tool for macOS developers. You keep one plain-text list of the apps you use, and heron installs them with Homebrew, brings their preferences across, and keeps every Mac in step through a private Git repository. Nothing arrives on a Mac until you have reviewed and accepted it.

It syncs **apps and their preferences only**. Keys, tokens, passwords, accounts and personal data are blocked by a built-in policy and never leave your Mac.

> **Status:** early and unreleased. Expect rough edges. heron backs up every file it changes, but keep your own backup before running `restore` on a Mac you care about.

## What it does

- **Homebrew apps.** A list of formulae, casks, taps and App Store apps in `heron.txt`, installed with `brew bundle`. heron checks that Homebrew is installed and up to date first, and asks before installing or updating it.
- **Apps installed outside Homebrew.** Finds apps you dragged into `/Applications`, matches them to casks, and predicts whether `brew install --cask --adopt` will work before you try it.
- **App settings.** Lists every key in an app's settings file. Press `x` on any key to keep it out of sync; excluded keys show struck through in red. Restores merge into your existing settings, keep comments and local-only keys, and back up first.
- **Sync between Macs.** Every change is committed and pushed to your private repository. Incoming changes from your other Macs are fetched, grouped by risk and shown to you; they are applied only after you accept them.
- **One terminal interface.** Four tabs, arrow keys, one line of hints at the bottom.

## Requirements

- macOS on Apple silicon or Intel
- [Homebrew](https://brew.sh) (heron offers to install it if missing)
- git, and the [GitHub CLI](https://cli.github.com) if you want heron to create the sync repository for you

## Install

### With Homebrew

```sh
brew tap themarinafoundry/tap
brew trust --tap themarinafoundry/tap   # Homebrew 6+ loads third-party taps only once trusted
brew install heron
```

Homebrew builds heron from source, so the first install takes a minute. `brew upgrade heron` gets new releases, and `brew install --HEAD heron` builds the latest `main`.

### From source

You need [Go](https://go.dev/dl/) 1.21 or newer. Go downloads the exact toolchain listed in `go.mod` automatically.

```sh
git clone https://github.com/themarinafoundry/heron.git
cd heron
make install                    # installs ~/.local/bin/heron, no sudo
make install PREFIX=/usr/local  # or install system-wide
heron --version
```

Or with `go install`:

```sh
go install github.com/themarinafoundry/heron/cmd/heron@latest
```

`make` builds `./bin/heron`, `make test` runs vet and the tests, and `make uninstall` removes the binary (run `heron sync schedule --off` first if you turned on the background check). To update, `git pull` and `make install` again.

## Quick start

On the Mac you already have set up:

```sh
heron doctor                        # check Homebrew
heron import                        # build heron.txt from what is installed (Space to pick, Enter to confirm)
heron capture                       # save the settings of supported apps
heron sync init --create my-macs    # create a private GitHub repo and push
```

On a new Mac:

```sh
heron sync init --clone https://github.com/<you>/my-macs.git
heron survey                        # preview what will be installed
heron land                          # install the apps
heron restore                       # bring their settings across
heron sync schedule --every 1h      # optional: notify me when another Mac changes something
```

Or run `heron` and do the same from the terminal interface.

## Terminal interface

Run `heron` with no arguments.

| Tab | Shows |
| --- | --- |
| **1 Homebrew** | Everything in `heron.txt`, what is missing, and apps on this Mac that are not in the list yet |
| **2 Outside Homebrew** | Apps installed by hand, their matching cask, and whether adopting it is likely to work |
| **3 Settings** | Apps with settings support. Open one to see each key; `x` excludes it |
| **4 Sync** | Your repository, unpushed and incoming changes, and the background check |

| Keys | Action |
| --- | --- |
| `↑` `↓` (or `j` `k`) | Move |
| `←` `→`, `1`–`4`, Tab | Switch tabs |
| `Enter` | Open (in Settings, opens an app's keys) |
| `Esc` / `q` | Back one level; `q` quits at the top level |
| PgUp/PgDn, Home/End, `g`/`G` | Page, or jump to top/bottom |
| `/` | Search |
| `Space` | Select |
| `?` | All keys for the current screen |
| `Ctrl+C` | Quit |

Each screen shows its own actions in the footer, for example `i` install, `x` exclude, `c` capture, `R` restore, `f` fetch, `a` accept. Every action that changes your Mac asks `y/N` first, and any key other than `y` means no.

## Commands

| Command | Also works as | What it does |
| --- | --- | --- |
| `heron` | | Open the terminal interface |
| `heron hunt` | `scan` | Find apps installed on this Mac |
| `heron catch <kind> <app>` | `add` | Add an app to the list, e.g. `heron catch cask zed` |
| `heron release [kind] <app>` | `remove` | Remove an app from the list |
| `heron survey` | `plan` | Preview what would change (`--json` for scripts) |
| `heron land` | `apply` | Install the listed apps on this Mac (`--dry-run` to preview) |
| `heron import` | | Create the list from what is installed now |
| `heron drift` | | List apps on this Mac that are not in the list |
| `heron adopt <cask>` | | Let Homebrew take over an app you installed by hand |
| `heron reinstall <cask>` | | Replace a hand-installed app with the cask (keeps preferences) |
| `heron trust <tap>` | | Trust a third-party tap on this Mac (`brew trust --tap`) |
| `heron settings <app>` | | List an app's settings keys and which are excluded or blocked |
| `heron capture [app...]` | | Save settings to the repository (`--dry-run` to preview) |
| `heron diff [app...]` | | Compare saved settings with this Mac |
| `heron restore [app...]` | | Merge saved settings into this Mac (`--dry-run`, `--yes`) |
| `heron settings add <app> <location>...` | | Sync settings for any app (see [Adding apps](#adding-apps)) |
| `heron sync` | | Push local changes and show incoming ones |
| `heron sync review` | | Review incoming changes by risk and accept them |
| `heron sync schedule --every 1h` | | Check for incoming changes in the background (`--off` to stop) |
| `heron doctor` | | Check that Homebrew is installed and up to date |
| `heron recipes check` | | Validate the built-in and custom app recipes |

Run `heron <command> --help` for every flag.

## The app list

`~/.config/heron/heron.txt` is plain text, one app per line, so you can edit it by hand and share it.

```text
# kind  name                             flags
tap     mongodb/brew
brew    mongodb/brew/mongodb-community   +service
brew    redis                            +service
cask    ghostty                          +settings
cask    zed                              +settings
cask    brave-browser
mas     497799835 Xcode
cask    orbstack                         @work
```

- **Kinds:** `tap`, `brew`, `cask`, `mas` (App Store: `mas <id> <name>`), `vscode`, `go`, `cargo`, `npm`, `uv`.
- **`+settings`** includes the app in the Settings tab. **`+service`** starts a formula as a background service.
- **`@tag`** limits an entry to Macs with that tag (tags are local to each Mac). Entries for a single Mac can also go in `machines/<short-hostname>.txt`.
- Third-party taps must be trusted on each Mac before Homebrew will load them. heron reads Homebrew's own trust list and never copies trust between Macs.

## Settings

Built-in support:

| App | Status | What is synced |
| --- | --- | --- |
| Ghostty | verified | config file (per key) and themes |
| Orca | verified | the settings section of `orca-data.json` |
| Rex | verified | `init.lua`, shortcuts and preferences |
| T3 Code | verified | settings, keybindings, interface settings and themes |
| Yaak | verified | app settings (not workspaces or requests) |
| Zed | verified | `settings.json`, `keymap.json`, `tasks.json`, themes and snippets |
| iTerm2 | documented | preferences and Dynamic Profiles |
| Visual Studio Code | documented | user settings, keybindings, snippets, profiles and the extensions list |
| PyCharm | experimental | code styles, color schemes, keymaps, templates, inspections and options from the newest version |

*Verified* recipes were checked against a real install, *documented* ones follow the vendor's documentation, and *experimental* ones may miss things.

- **`capture`** saves only allowed keys to `settings/<app>/` in your repository.
- **`diff`** shows what differs between the repository and this Mac.
- **`restore`** merges saved keys into this Mac. It never deletes local-only keys, keeps comments in JSON-with-comments files, writes through symlinks (so a dotfiles repo keeps working), and refuses to run while an app that rewrites its settings is open. Before changing anything it backs up every affected file to `~/.local/state/heron/backups/<app>/<time>/`.
- **Exclusions** you set with `x` are saved in `settings/<app>/exclude.txt` and follow you to every Mac.

## Adding apps

There are two ways to add settings support for an app that is not built in.

**Open a pull request** to make it built in for everyone. Add a recipe in `recipes/` that says where the app keeps its settings; [CONTRIBUTING.md](CONTRIBUTING.md) walks through it.

**Or tell heron where the settings are.** No pull request needed. List the locations in `~/.config/heron/app-settings.toml`, which syncs with the rest of your configuration:

```toml
[[app]]
name       = "Raycast"
cask       = "raycast"             # optional: links it to heron.txt
bundle_id  = "com.raycast.macos"   # optional: lets heron check whether it is running
quit_first = true                  # optional: refuse to restore while it is open
locations  = [
  "~/.config/raycast/",
  "~/Library/Preferences/com.raycast.macos.plist",
]
```

or from the terminal:

```sh
heron settings add "Raycast" ~/.config/raycast/ ~/Library/Preferences/com.raycast.macos.plist --cask raycast
heron settings remove "Raycast"     # or name single locations to remove
```

JSON files are listed key by key (so `x` works on them), folders are synced file by file, `~/Library/Preferences/*.plist` files go through `defaults` rather than being copied, and anything else is synced as a whole file. Locations must be inside your home folder. Using the same cask as a built-in app adds your locations to it.

## Sync between Macs

```sh
heron sync init --create my-macs          # new private GitHub repo (uses gh)
heron sync init --remote <url>            # existing empty private repo
heron sync init --clone <url>             # another Mac joining
```

- **Outgoing:** `catch`, `release`, `capture`, `settings add`, the `x` key and similar changes are committed and pushed automatically. If you are offline the commit waits and is pushed next time. heron never force-pushes.
- **Incoming:** `heron sync review` (or `f` then `a` in the Sync tab) shows what changed, most risky first:
  - **HIGH:** new taps (third-party ones are flagged), new apps, and every changed line of scripts an app runs at startup, such as `init.lua`.
  - **MEDIUM:** settings changes, with old → new values.
  - **LOW:** exclusions and removals.

  Accepting updates the repository only. Run `heron land` and `heron restore` afterwards, after checking their previews.
- **Background check:** `heron sync schedule --every 1h` installs a LaunchAgent that fetches and sends a macOS notification when something new arrives. It never merges or applies anything. It needs Git authentication that works without a prompt, for example `gh auth setup-git`.

## Privacy and safety

- The policy in [`policy/sensitive.toml`](policy/sensitive.toml) blocks keys and values that look like secrets, identities or personal data (tokens, API keys, passwords, emails, phone numbers, account and device IDs). It never reads paths such as `~/.ssh`, `~/.aws` or the keychain. Recipes and custom locations cannot override it.
- Blocked keys show locked and masked in the Settings tab and are never captured, committed, printed or restored.
- Every commit is scanned again before it is made. If anything matches, the commit is refused and heron names the file and rule, never the value. Symlinks and files over 1 MiB are refused too.
- Incoming changes are applied only after you review them.
- The policy is a safety net, not a guarantee. Use a **private** repository, and look over what `heron capture --dry-run` shows before your first sync.

## Files

| Path | What |
| --- | --- |
| `~/.config/heron/` | Your configuration; this folder is the sync repository |
| `~/.config/heron/heron.txt` | The app list |
| `~/.config/heron/app-settings.toml` | Settings locations you added |
| `~/.config/heron/settings/<app>/` | Captured settings and `exclude.txt` |
| `~/.local/state/heron/` | Local to this Mac: tags, caches, backups, logs, last approved sync |

Set `HERON_CONFIG_DIR` and `HERON_STATE_DIR` to use other locations.

## Contributing

Recipes for new apps are the most useful contribution; see [CONTRIBUTING.md](CONTRIBUTING.md). For code changes:

```sh
make test     # go vet + go test ./...
make          # build ./bin/heron
```

Tests never touch your real configuration or Homebrew; they use temporary folders and fake commands.

By contributing, you agree that your contributions are licensed under the MIT License.

## License

[MIT](LICENSE) © 2026 The Marina Foundry
