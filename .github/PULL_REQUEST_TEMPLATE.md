<!-- Adding or fixing an app recipe? Fill in this section. Otherwise delete it and describe your change. -->

## Recipe: <App name>

- **Cask:** `<token>` (`brew info --cask <token>`)
- **App version:**
- **macOS version:**
- **Status:** verified / documented / experimental

### Where the settings live

<!-- Each path or preference domain, and how you found it (docs link, or the find/defaults commands you ran). -->

| Path or domain | What it holds | Section |
|---|---|---|
| | | |

### What is left out, and why

<!-- Tokens, IDs, window state, paths, caches. These should also be under [never] in the recipe. -->

### Test output

<details><summary><code>heron recipes check</code></summary>

```
paste here
```
</details>

<details><summary><code>heron capture &lt;app&gt; --dry-run</code></summary>

```
paste here
```
</details>

### Checklist

- [ ] One app in this pull request
- [ ] Preferences only: no keys, tokens, passwords, cookies, licences, accounts, device IDs or personal data
- [ ] `heron recipes check` reports 0 values blocked by `policy/sensitive.toml`
- [ ] `[[json]]`, `[[defaults]]` and `[[sqlite]]` sections use `include`, not only `exclude`
- [ ] No paths outside `~`, none in Containers, Keychains, Cookies or browser profiles
- [ ] Plists use `[[defaults]]`, not `[[file]]`
- [ ] `quit_first = true` if the app rewrites these settings while running
- [ ] For `status = "verified"`: restored on a second Mac or a fresh user account, and the app opened with the settings
