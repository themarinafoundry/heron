<p align="center">
  <img src="design/icon/heron.svg" alt="heron" width="128" height="128">
</p>

<h1 align="center">heron</h1>

<p align="center">
  Set up a new Mac the way you like it: your apps, their settings, kept in sync across your Macs.
</p>

---

heron keeps a plain-text list of your apps, installs them with Homebrew, and carries their settings to your other Macs through a private GitHub repository. Nothing changes on a Mac until you've reviewed it.

It syncs **apps and their settings only**. Keys, tokens, passwords and personal data are blocked and never leave your Mac.

## Install

```sh
brew tap themarinafoundry/tap
brew trust --tap themarinafoundry/tap
brew install heron
```

Needs macOS and [Homebrew](https://brew.sh). Sync through GitHub also needs Git and, for GitHub over HTTPS, the [GitHub CLI](https://cli.github.com): `heron sync init` offers to install them and sign you in to GitHub, asking before each step.

## Get started

### On the Mac you already use

**1. Import** your apps into `heron.txt`. Pick with Space, confirm with Enter.

```sh
heron import
```

**2. Capture** the settings of supported apps.

```sh
heron capture
```

**3. Sync** to a new private GitHub repository.

```sh
heron sync init --create my-macs
```

### On a new Mac

**4. Land** your apps: get the list from GitHub, then install them. `heron land` shows what isn't installed yet and lets you choose (Space toggles, Enter installs); `heron land --all` installs everything without asking.

```sh
heron sync init --clone https://github.com/<you>/my-macs.git
heron land
```

**5. Restore** their settings. heron backs up every file before changing it.

```sh
heron restore
```

That's it. Add `--dry-run` to `capture`, `land` or `restore` to preview first.

### Without Git: copy one file

Skip step 3 and carry `heron.json`, in the same format Git sync uses (AirDrop, USB, email):

```sh
heron export ~/Desktop/heron.json      # on the Mac you already use, after capture
heron import ~/Desktop/heron.json      # on the new Mac: shows what changes, asks y/N
heron land && heron restore
```

The file holds your app list, any custom settings locations, and every captured settings file with the place it restores to. It goes through the same privacy checks as Git sync, and `import` backs up anything it replaces. If Git sync is also set up, importing commits and pushes the result.

### Profiles: a different set of apps for another machine

Keep a smaller setup for a VM, or a work Mac, alongside your main one. Each profile is its own file with its own app list and settings.

```sh
heron profile create vm      # on your Mac: pick the apps the VM needs (Space, then Enter)
heron profile                # list profiles; * marks the one this Mac uses
```

On the VM:

```sh
heron sync init --clone https://github.com/<you>/my-macs.git --profile vm
heron land && heron restore
```

Or without Git: `heron export --profile vm ~/Desktop/vm.json`, then `heron import ~/Desktop/vm.json` on the VM. Switch a machine later with `heron profile use <name>`. Profiles don't change each other: adding an app on your Mac doesn't add it to the VM.

## Day to day

- **Add or remove an app:** `heron catch cask zed` / `heron release zed`
- **Install one app from the list:** `heron land ghostty`. heron then offers to restore its saved settings.
- **Install another profile's apps without switching to it:** `heron land --profile vm`
- **Uninstall an app:** `heron uninstall ghostty`. heron asks first, and asks again whether to take it off the list too.
- **Save settings again after changing them:** `heron capture`
- **Bring in changes from your other Macs:** `heron sync review`, then `heron land` and `heron restore`
- **Get notified when another Mac changes something:** `heron sync schedule --every 1h`

Changes you make are committed and pushed automatically. Changes from other Macs wait until you accept them.

Or just run `heron`: ↑↓ to move, Tab to switch between profiles and apps, Space to mark an app to add `[+]` or remove `[-]`, and `q` to quit (heron asks before saving). Every screen uses the same keys: `q` quits and `Esc` goes back.

## Supported apps

| App | What is synced |
| --- | --- |
| Antidote | plugin list (`.zsh_plugins.txt`) |
| Ghostty | config and themes |
| iTerm2 | preferences and Dynamic Profiles |
| Orca | settings |
| PyCharm | code styles, color schemes, keymaps, templates |
| Rex | `init.lua`, shortcuts and preferences |
| T3 Code | settings, keybindings and themes |
| Visual Studio Code | settings, keybindings, snippets, profiles and extensions |
| Yaak | app settings |
| Zed | settings, keymap, tasks, themes and snippets |
| Zsh | `.zshrc` |

In the terminal interface, open an app in the Settings tab and press `x` on any key to keep it out of sync.

### Any other app

Tell heron where its settings live:

```sh
heron settings add "Raycast" ~/.config/raycast/ ~/Library/Preferences/com.raycast.macos.plist
```

This is saved in `~/.config/heron/app-settings.toml`, which you can also edit by hand. To make an app built in for everyone, open a pull request with a recipe; see [CONTRIBUTING.md](CONTRIBUTING.md).

## Privacy and safety

- A built-in [policy](policy/sensitive.toml) blocks anything that looks like a secret, account or personal data, and never reads places like `~/.ssh`, `~/.aws` or the keychain. Every commit is checked again before it's made.
- A file with a secret in it (for example an API key exported in `.zshrc`) is skipped whole. Move the secret to a file heron doesn't sync, such as `~/.zshrc.local`, and source it.
- `restore` merges into your existing settings, keeps anything that exists only on this Mac, and backs up first to `~/.local/state/heron/backups/`.
- Use a **private** repository.

## Commands

| Command | Also works as | What it does |
| --- | --- | --- |
| `heron` | | Open the terminal interface |
| `heron import` | | Create the list from what's installed |
| `heron export <file>` | | Write the list and captured settings to one JSON file |
| `heron import <file>` | | Load a file made with `export` |
| `heron capture [app...]` | | Save app settings |
| `heron sync init` | | Connect to GitHub (`--create`, `--clone` or `--remote`) |
| `heron land [app...]` | `apply` | Install apps from the list: choose, `--all`, or name them |
| `heron restore [app...]` | | Bring saved settings into this Mac |
| `heron survey` | `plan` | Preview what `land` would do |
| `heron catch <kind> <app>` | `add` | Add an app to the list |
| `heron release <app>` | `remove` | Remove an app from the list |
| `heron uninstall <app>...` | | Uninstall apps from this Mac (`--release` also takes them off the list) |
| `heron hunt` | `scan` | Find apps installed on this Mac |
| `heron drift` | | Apps on this Mac that aren't in the list |
| `heron diff [app...]` | | Compare saved settings with this Mac |
| `heron settings <app>` | | Show an app's settings |
| `heron sync review` | | Review and accept changes from other Macs |
| `heron sync schedule` | | Check for changes in the background |
| `heron profile` | | List profiles (`create`, `use`, `delete`) |
| `heron adopt <cask>` | | Let Homebrew manage an app you installed by hand |
| `heron doctor` | | Check Homebrew |

Run `heron <command> --help` for all flags.

## The app list

`~/.config/heron/heron.txt` is plain text, one app per line:

```text
brew    redis                            +service
cask    ghostty                          +settings
cask    zed                              +settings
mas     497799835 Xcode
```

Kinds are `tap`, `brew`, `cask` and `mas` (App Store), plus `vscode`, `go`, `cargo`, `npm` and `uv`. `+settings` syncs the app's settings and `+service` starts a formula as a background service.

The Git repository tracks only `profiles/default.json`, one `profiles/<name>.json` per extra profile, and `.gitignore`. They use the same format as `heron export`, without the export timestamp. `~/.config/heron/` is the expanded copy of the profile this Mac uses: heron packs it into that profile's file before each commit and unpacks incoming changes after clone or acceptance, backing up replaced files to `~/.local/state/heron/backups/sync/<time>/`. Edit `heron.txt` by hand, not the JSON files: heron regenerates them.

## Build from source

```sh
git clone https://github.com/themarinafoundry/heron.git
cd heron
make install    # installs ~/.local/bin/heron
```

Or `go install github.com/themarinafoundry/heron/cmd/heron@latest`. Needs [Go](https://go.dev/dl/) 1.21 or newer.

## Changes

See [CHANGELOG.md](CHANGELOG.md) for what changed in each version.

## Contributing

New app recipes are the most useful contribution; see [CONTRIBUTING.md](CONTRIBUTING.md). Run `make test` before opening a pull request. Contributions are licensed under MIT.

## License

[MIT](LICENSE) © 2026 The Marina Foundry
