# Contributing

## Scope

heron syncs **apps and their preferences**. It does not sync API keys, tokens, passwords, cookies, licence keys, signed-in accounts, device or install IDs, or personal data such as emails, names, phone numbers and addresses. A recipe that tries to include them is rejected, and [`policy/sensitive.toml`](policy/sensitive.toml) is intended to block them during capture and commit. There is no flag to turn that off.

## Adding settings support for an app

A pull request is optional: users can add settings locations themselves in `app-settings.toml` or with `heron settings add` (see [Any other app](README.md#any-other-app)). Policy still blocks secrets and personal data in custom locations. Pull requests are welcome to make an app built in for everyone: add a recipe in `recipes/` describing where the app keeps its settings and which parts are safe to copy to another Mac.

### 1. Find where the app keeps its settings

Change one setting in the app, then see which files changed:

```sh
touch /tmp/before
# change a setting in the app, then quit it
find ~/Library/Preferences ~/Library/Application\ Support ~/.config ~ -maxdepth 3 -newer /tmp/before -type f 2>/dev/null | grep -v Caches
```

Common places, in the order to check them:

| Where | Typical contents | Recipe section |
|---|---|---|
| `~/.config/<app>/` | JSON, TOML, Lua or plain config files | `[[file]]` |
| `~/Library/Application Support/<app or bundle id>/` | `settings.json`, sometimes a SQLite database | `[[file]]`, `[[json]]`, `[[sqlite]]` |
| `~/Library/Preferences/<bundle id>.plist` | native macOS app preferences | `[[defaults]]` (never `[[file]]`) |
| `~/.<app>/` | dotfolders used by CLI-first and Electron apps | `[[file]]`, `[[json]]` |

Find the bundle id with `osascript -e 'id of app "AppName"'`. Read a plist with `defaults read <bundle id>`, never by copying the `.plist` file: macOS caches preferences in memory and will overwrite a copied file.

### 2. Decide what must never leave the Mac

Leave out anything that is specific to one Mac or one login:

- sign-in sessions, tokens, cookies, licence keys, API keys
- device and installation IDs (`*-id`, `host-id`, `machine*`)
- window positions and sizes, recent files, last-opened project
- absolute paths that may differ between Macs, proxy settings
- caches, logs, crash reports, databases of user content

List what you excluded under `[never]` so reviewers can see you considered it. Don't rely on the policy file to catch these for you: it is a safety net, and anything it blocks shows up as a warning every time someone captures.

### 3. Write the recipe

`recipes/<cask token>.toml` (or the formula name, for command-line tools):

```toml
schema      = 1
name        = "Zed"                       # display name
cask        = "zed"                       # Homebrew cask (or tap/cask)
                                          # use formula = "antidote" for a command-line tool,
                                          # or system = true for something macOS ships (zsh)
bundle_id   = "dev.zed.Zed"
quit_first  = false                       # true if the app overwrites settings while running
status      = "verified"                  # verified | documented | experimental
verified_on = "Zed 1.31.0, macOS 27.2.1, 2026-12-09"
docs        = ["https://zed.dev/docs/configuring-zed"]

[[file]]                                  # copied as-is; trailing / means a folder
path     = "~/.config/zed/settings.json"

[[file]]
path     = "~/.config/zed/tasks.json"
optional = true                           # skip quietly if it doesn't exist

[never]
items = ["~/Library/Application Support/Zed/   # caches and language servers"]
```

Other sections, for settings mixed with things that must not sync:

```toml
[[json]]                                  # only listed keys are read and written
path    = "~/Library/Application Support/orca/profiles/local-default/orca-data.json"
guard   = { key = "schemaVersion", equals = 1 }   # refuse to write if the format changes
include = ["settings.theme", "settings.editor*"] # dotted paths, * wildcards
exclude = ["settings.*Migrated*"]

[[defaults]]                              # a macOS preferences domain, via defaults export/import
domain  = "com.superlogical.rex"
include = ["Workspace.*"]
exclude = ["Workspace.lastFocusedSession"]

[[sqlite]]                                # one row of one table
path    = "~/Library/Application Support/app.yaak.desktop/db.sqlite"
table   = "settings"
where   = "id = 'default'"
columns = ["theme", "editor_font_size"]
```

Rules a recipe must follow:

1. **`[[json]]`, `[[defaults]]` and `[[sqlite]]` list what to include.** Exclude-only lists are rejected: an app update can add a secret next to your settings, and an include list keeps it out.
2. **Paths stay under `~`** and never point into `~/Library/Containers`, `~/Library/Keychains`, `~/Library/Cookies` or browser profiles.
3. **Symlinks are supported.** Both their original path and resolved target must pass the never-read rules.
4. **Plists go through `[[defaults]]`**, never `[[file]]`.
5. **Preferences only.** Nothing that matches `policy/sensitive.toml`: no keys, tokens, accounts, IDs or personal data. `heron recipes check` inspects available directory contents and reports warnings for sections it cannot inspect. A verified recipe must ultimately report 0 blocked.
6. **`status = "verified"` means you tested a round trip:** capture on one Mac, restore on another (or a fresh user account), and the app opened with your settings. Use `documented` if the paths come from the app's docs but you haven't tested, and `experimental` if they come from neither.

### 4. Test it

```sh
heron recipes check recipes/<app>.toml   # parses, checks rules, shows what would be captured
heron capture <app> --dry-run           # lists files and keys, touches nothing
```

Paste the output of both into the pull request.

### 5. Open the pull request

Title it `recipe: <App name>`. The template asks for the app version, macOS version, how you found the paths and the test output. One app per pull request.

## Fixing a recipe

When an app moves its settings, update `path`, bump `verified_on`, and say in the pull request which app version made the change.

Exclusions are stored in `settings/<app>/exclude.txt`, one `<section id> :: <key>` per line. A section id is the home-relative file path, defaults domain, or `extensions`; files inside directories use their own paths. Ghostty keys use zero-based occurrence suffixes such as `keybind[0]`.
