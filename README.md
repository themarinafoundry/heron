<p align="center">
  <img src="design/icon/heron.svg" alt="heron" width="128" height="128">
</p>

<h1 align="center">heron</h1>

<p align="center">
  Set up a new Mac the way you like it: your apps, their settings, kept in sync across your Macs.
</p>

---

heron keeps **profiles**: lists of your apps with their settings, one file each. You edit profiles by comparing them with the Mac in front of you, apply one to a Mac to install its apps and restore its settings, and share them through a private GitHub repository. Nothing changes on a Mac, and nothing changes on GitHub, until you've seen what will change and said yes.

It syncs **apps and their settings only**. Keys, tokens, passwords and personal data are blocked and never leave your Mac.

## Install

```sh
brew tap themarinafoundry/tap
brew trust --tap themarinafoundry/tap
brew install heron
```

Needs macOS and [Homebrew](https://brew.sh); if a Mac doesn't have Homebrew, heron offers to install it the first time you run it. Sharing through GitHub also needs Git and, for GitHub over HTTPS, the [GitHub CLI](https://cli.github.com): the first `heron push` or `heron pull` offers to install them and sign you in, asking before each step.

## Four commands

| Command | What it does |
| --- | --- |
| `heron scout` | Compare this Mac with each profile and edit the profiles. Changes only the profile files. |
| `heron land <profile>` | Make this Mac match a profile: install its apps, uninstall Homebrew apps it doesn't list, restore its settings. |
| `heron push` | Send the profile files to GitHub. Lists what it overwrites there and asks first. |
| `heron pull` | Get profile changes from GitHub. Lists them and asks first. Installs nothing. |

Run `heron` on its own to see them.

## Get started

### On the Mac you already use

**1. Scout.** heron shows your profiles on the left and this Mac's apps on the right. Press Space on the apps you want in the profile, then `q` and `y` to save.

```sh
heron scout
```

Adding an app saves this Mac's settings for it too, such as Ghostty's config or your `.zshrc`.

**2. Push** the profiles to a new private GitHub repository. The first push asks whether to create one (`c`) or connect one you have (`o`).

```sh
heron push
```

### On a new Mac

**3. Pull** the profiles. The first pull asks for the repository: choose `o` and paste its URL.

```sh
heron pull
```

**4. Land** a profile: heron lists every change, ticked, and you choose with Space and apply with Enter. Uninstalls start unticked. `--all` makes every change (and asks before uninstalling), `--dry-run` only lists them.

```sh
heron land default
```

heron backs up every settings file before changing it, to `~/.local/state/heron/backups/`.

### Without Git: copy one file

```sh
heron export default ~/Desktop      # on the Mac you already use: writes ~/Desktop/default.json
heron import default ~/Desktop      # on the new Mac: saves it as profile default
heron land default
```

The file holds the profile's app list and saved settings, with the place each one restores to. It goes through the same privacy checks as GitHub.

### Profiles: a different set of apps for another machine

Keep a smaller setup for a VM or a work Mac next to your main one. Each profile has its own app list and settings; changing one never changes another.

```sh
heron profile create vm                  # an empty profile; add apps with heron scout
heron profile create vm --from default   # or pick apps from another profile
heron profile                            # list profiles; ● marks the one last landed here
```

Then on the VM: `heron pull` and `heron land vm`.

## Day to day

- **Add an app to a profile, or take one out:** `heron scout`, choose the profile, Space on the app (`[+]` add, `[-]` remove), `q`, `y`. Then `heron push`.
- **Changed an app's settings?** `heron scout` marks it "settings differ". Enter shows how; `u` marks `[~]` to save this Mac's settings into the profile.
- **Another Mac changed a profile:** `heron pull` shows the changes, then `heron land <profile>` applies them here.
- **Both Macs changed the same profile:** `heron push` keeps the other Mac's changes and, where both changed the same file, uses this Mac's version. `heron pull` asks which one to keep. heron never force-pushes.

In `heron scout`: ↑↓ move, Tab switches between profiles and apps, Space marks, `u` saves settings, Enter shows differences, `q` quits (asking before it saves). Green is in the profile, yellow is only on this Mac, red is only in the profile.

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
| Zsh | `.zshrc` and Powerlevel10k's `.p10k.zsh` |

Other apps are installed and uninstalled, without settings. To add settings for an app, open a pull request with a recipe; see [CONTRIBUTING.md](CONTRIBUTING.md).

## Privacy and safety

- A built-in [policy](policy/sensitive.toml) blocks anything that looks like a secret, account or personal data, and never reads places like `~/.ssh`, `~/.aws` or the keychain. Every commit is checked again before it's made.
- A settings file with a secret in it (for example an API key exported in `.zshrc`) stops heron with an error that names the line, and nothing is saved. Move the secret to a file heron doesn't sync, such as `~/.zshrc.local`, and source it.
- `heron land` merges settings into your existing ones, keeps anything that exists only on this Mac, and backs up first to `~/.local/state/heron/backups/`.
- Use a **private** repository.

## Commands

| Command | What it does |
| --- | --- |
| `heron scout` | Compare this Mac with each profile and edit the profiles |
| `heron land <profile> [--all \| --pick] [--dry-run]` | Install, uninstall and restore settings to match a profile |
| `heron push` | Send the profile files to GitHub |
| `heron pull` | Get profile changes from GitHub |
| `heron export <profile> <file>` | Write a profile to one JSON file; a folder gets `<profile>.json` |
| `heron import <profile> <file>` | Save a file from `export` as a profile; a folder means its `<profile>.json` |
| `heron profile create <name> [--from <profile>]` | Make a profile |
| `heron profile delete <name>` | Delete a profile (not `default`) |

## The profile files

Each profile is `~/.config/heron/profiles/<name>.json`, and nothing else in that folder matters: it is a Git repository tracking only `profiles/` and `.gitignore`. A profile's `apps` list uses one line per app:

```text
brew redis +service
cask ghostty +settings
mas 497799835 Xcode
```

Kinds are `tap`, `brew`, `cask` and `mas` (App Store), plus `vscode`, `go`, `cargo`, `npm` and `uv`. `+service` starts a formula as a background service. Its `settings` hold each saved settings file with the place it restores to. Edit profiles with `heron scout` rather than by hand.

Upgrading from heron 0.2: the first command moves the old working copy in `~/.config/heron` (`heron.txt`, `settings/`) into its profile file, once, and keeps a backup in `~/.local/state/heron/backups/folder-<time>/`.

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
