# Releasing heron

Versions follow [Semantic Versioning](https://semver.org) and the git tag is the only place the version lives.

| Change | Bump | Example |
| --- | --- | --- |
| Bug fix | patch | `v0.1.0` → `v0.1.1` |
| New command, recipe or feature | minor | `v0.1.1` → `v0.2.0` |
| Breaking change to commands or to `heron.txt`, `app-settings.toml`, `exclude.txt`, recipe or policy schema | minor before 1.0, major after | `v0.2.0` → `v0.3.0` |

Ship an automatic migration with any format change when you can.

## Steps

1. Make sure CI is green on `main`.
2. In [CHANGELOG.md](CHANGELOG.md), rename `## [Unreleased]` to `## [0.2.0] - <date>`, add a fresh empty `## [Unreleased]` above it, and update the compare links at the bottom. Write for people who use heron: what they can do now, what changed, and anything they must do (mark it **Breaking**).
3. Commit, then tag and push:

   ```sh
   git checkout main && git pull
   git tag -a v0.2.0 -m "heron 0.2.0"
   git push origin main v0.2.0
   ```

4. The [Release workflow](.github/workflows/release.yml) runs the tests on macOS, creates the GitHub release with that version's CHANGELOG section as its notes (it fails if the section is missing), and updates `Formula/heron.rb` in [themarinafoundry/homebrew-tap](https://github.com/themarinafoundry/homebrew-tap). Tags with a hyphen (`v0.2.0-rc.1`) become pre-releases and leave the formula alone.
5. Check: `brew update && brew upgrade heron && heron --version`.

The tap update needs a `HOMEBREW_TAP_TOKEN` secret in this repository: a fine-grained token with **Contents: read and write** on `themarinafoundry/homebrew-tap` only. Without it, the workflow prints the formula and you copy it to the tap by hand.
