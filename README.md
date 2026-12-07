# wpkget

A minimal package manager that pulls compiled binaries directly from GitHub and GitLab releases (gitlab.com and self-hosted instances) Sysinternals tools and AgileBits (1Password) products. It targets Windows first and also builds for Linux and macOS.

## Installation

```
go install github.com/deese/wpkget/src/cmd/wpkget@latest
```

Or download the latest release archive for your platform (`wpkget_<os>_<arch>.zip` on Windows, `.tar.gz` elsewhere) and place the binary in a directory on your `PATH`. `wpkget version` prints the installed version.

## Configuration

wpkget looks for its config file at a platform-specific default location.
Override with the `--config` flag or the `WPKGET_CONFIG` environment variable.
The file is created automatically with commented defaults on first run.

| OS      | Default path |
|---------|-------------|
| Windows | `%APPDATA%\wpkget\config.yaml` |
| Linux   | `$XDG_CONFIG_HOME/wpkget/config.yaml` (fallback: `~/.config/wpkget/config.yaml`) |
| macOS   | `$XDG_CONFIG_HOME/wpkget/config.yaml` (fallback: `~/.config/wpkget/config.yaml`) |

The default `bin_dir` is also platform-specific:

| OS      | Default `bin_dir` |
|---------|------------------|
| Windows | `%APPDATA%\wpkget\bin` |
| Linux / macOS | `~/.local/bin` |

```yaml
# config.yaml
bin_dir: "C:\\tools\\bin"       # destination folder for installed binaries

# Optional: zipdown service for AV scanning / caching of bare .exe assets.
zipdown_url: ""
zipdown_token: ""

# User-Agent sent with every HTTP request (GitHub API + asset downloads).
# Defaults to "wpkget". Override per-run with --user-agent.
user_agent: "wpkget"

# Download progress bar: auto (terminals only), always or never.
# Override per run with --progress.
progress: auto

# Modern terminal output (colors, aligned columns, live progress, summary).
# Off by default; override per run with --modern / --no-modern.
modern_term: false

# Optional: GitHub API token (see "GitHub token" below).
github:
  token_pass: github/wpkget

# Optional: take the .zip when a release also offers a bare .exe (see "Install a package").
# prefer_zip: true

# Optional: only install releases at least this old (see "Minimum release age").
# min_release_age: 48h

# Optional: what --all leaves out (see "Excluding files from --all"). Shown here with its defaults.
# exclude_from_all: ["LICENSE*", "README*", "COPYING*", "NOTICE*", "THIRD-PARTY-NOTICES*"]

# Optional: generic proxy of https://github.com/ (see "GitHub remote" below).
# github_remote: https://artifactory.example.com/artifactory/github-generic-remote

# Optional: self-hosted GitLab instances (see "GitLab" below).
gitlab_hosts:
  git.example.com:
    token_pass: gitlab/example
pass_cmd: winpass
```

## Usage

### Install a package

Download and install the latest release of a GitHub or GitLab repository.

```
wpkget install <user/repo> [...]
         [--provider <p>]     source provider: github (default), gitlab, sysinternals, agilebits or herdr
         [--name <binary>]    rename the installed binary (single repo only)
         [--match <pattern>]  glob to select the release asset
         [--all]              copy all archive contents to bin-dir
         [--bin-dir <path>]   destination directory for this package (saved per-package)
         [-r, --file <list>]  also install the packages listed in a file
```

A list file has one package per line, with the same options as the command line (`--name`, `--match`, `--all`, `-p`). The repo comes first; blank lines and `#` comments are ignored; quote values containing spaces. `--provider` on the command line is the default for lines without `-p`; `--name`, `--match` and `--all` on the command line apply only to repos given on the command line.

```
# tools.txt
junegunn/fzf
BurntSushi/ripgrep --match "*windows-msvc*.zip"
neovim/neovim --name nvim
sysinternals/autoruns -p sysinternals
```

```
wpkget install -r tools.txt
```

Example:

```
wpkget install junegunn/fzf
wpkget install cli/cli
wpkget install BurntSushi/ripgrep --match "*windows-msvc*.zip"
wpkget install neovim/neovim --name nvim
wpkget install https://gitlab.com/group/project
```

wpkget selects the release asset built for your operating system and architecture, among files ending in `.zip`, `.tar.gz`, `.gz` or `.exe` (and bare extensionless binaries on Linux and macOS). Use `--match` when the choice is ambiguous; `wpkget show <repo>` lists the available assets, and `--verbose` prints how the choice was made.

When a release offers both a `.zip` and another format (typically a bare `.exe`), the first one the provider lists is used. Set `prefer_zip: true` in the config to always take the `.zip` in that case; a package can override it with `prefer_zip: true|false` in `packages.yaml`. It also applies inside a `--match` pattern, but never widens it, and a release that only ships an `.exe` still gets the `.exe`. Check with `--verbose`, because a `.zip` that is not the tool itself (for example `tool_symbols.zip`) would also win over the `.exe` if it passes the OS and architecture filters; use `--match` or `prefer_zip: false` for that package.
The binary is extracted (if compressed) and moved to `bin_dir`. The archive is deleted afterward.

### Several tools in one repository

When a release ships more than one tool (for example `docview` and `tdv`), append `:<alias>` to the repo. Each `repo:alias` is tracked, updated, checked and removed on its own, next to the plain `repo`.

```
wpkget install deese/docview          # the tool picked by the usual heuristics
wpkget install deese/docview:tdv      # only assets whose name contains "tdv"
wpkget update deese/docview:tdv
wpkget remove deese/docview:tdv
```

Without `--match`, the alias keeps only the assets whose name contains it (case-insensitive); the usual OS, architecture and `.zip` rules then choose among them. The alias is also the default name of the installed binary (`tdv.exe`), unless `--name` is given. If no asset contains the alias the install fails with exit code 2 instead of falling back to another tool. An explicit `--match` replaces the alias filter, and is saved as for any other package. `:alias` applies to `install`, `get`, `update`, `remove`, `url` and `show`, and to list files; it does not apply to URL arguments.

### Download a release without installing it

`get` is a one-off download: it resolves, downloads, verifies and extracts a release like `install` does, but leaves the result in the current directory. It never touches `bin_dir` or `packages.yaml`, so nothing becomes tracked or updatable.

```
wpkget get <user/repo> [...]
         [--tag/-t <tag>]     release tag to download (default: the latest release)
         [--out/-o <dir>]     output directory (default: the current directory)
         [--match <pattern>]  glob to select the release asset
         [--name <binary>]    name for the extracted binary (single repo only)
         [--all]              extract the whole archive into <repo>-<tag>/
         [--no-extract]       keep the downloaded file as is
         [--force]            overwrite an existing destination
         [--provider/-p <p>]  source provider: github (default), gitlab, sysinternals, agilebits or herdr
```

Examples:

```
wpkget get deese/wpkget                 # latest wpkget binary, next to your terminal
wpkget get cli/cli --tag 2.67.0         # a specific release ("v2.67.0" is tried too)
wpkget get BurntSushi/ripgrep --all -o D:\tmp
wpkget get junegunn/fzf --no-extract    # keep the .zip untouched
```

The path of what was written is printed on stdout and nothing else, so it can be used in scripts (`$(wpkget get cli/cli)`); the download notice and the progress bar go to stderr. With the modern output a `↓` row is shown instead, followed by the path.

- Without `--tag` the latest release is used. With `--tag` the exact tag is requested first and, if it does not exist, the same tag with the `v` prefix added or removed (`1.2.3` and `v1.2.3`).
- An existing destination is refused before anything is downloaded, unless `--force` is given. With `--all` a directory that exists and is empty is accepted.
- The same checks as `install` apply: size and SHA-256 verification, timeouts, and your proxy's own inspection.
- It does not replace running programs. To update wpkget itself, `get` the new binary and swap it manually: `wpkget get deese/wpkget` leaves `wpkget.exe` in the current directory. If that is the running binary, Windows will normally refuse to overwrite it even with `--force`, so run it from another directory or use `--out`.

### GitHub token

Anonymous requests to the GitHub API are limited to 60 per hour, which a long package list exhausts (`HTTP 403`, "API rate limit exceeded"). A token raises the limit to 5 000 per hour. It needs no scopes for public repositories.

```yaml
github:
  token_env: GITHUB_TOKEN       # environment variable holding the token (this is the default)
  token_pass: github/wpkget     # or a pass/winpass entry (first line is used)
pass_cmd: winpass               # defaults to winpass on Windows, pass elsewhere
```

The environment variable is checked first, then the `pass` entry (`<pass_cmd> show <entry>`). With `winpass`: `winpass insert github/wpkget`, then set `token_pass` as above.

- The lookup is lazy and runs once per run, so `pass` is only invoked (and may prompt for a passphrase) when a request actually reaches the API.
- If `token_pass` is set but the lookup fails, the command fails instead of silently falling back to anonymous requests.
- The token is only sent to `api.github.com`, never to asset downloads.
- `pass_cmd` is looked up in `PATH`; use an absolute path (`pass_cmd: C:\Users\you\bin\winpass.exe`) if that is not reliable in your environment.

### Sysinternals

Sysinternals tools are published as zips on `download.sysinternals.com`, not as GitHub releases. Use `--provider sysinternals` and the last segment of the tool's Microsoft Learn URL (`learn.microsoft.com/sysinternals/downloads/<tool>`) as the repo; the owner is ignored and the case does not matter.

```
wpkget install --provider sysinternals sysinternals/process-explorer
wpkget install -p sysinternals sysinternals/autoruns sysinternals/pstools
wpkget show -p sysinternals sysinternals/sysinternals-suite
```

```yaml
packages:
  - repo: sysinternals/process-explorer
    provider: sysinternals
    version: v17.2-2026-10-15
```

The markdown source of the tool's Learn page (the `MicrosoftDocs/sysinternals` repository, read from `raw.githubusercontent.com`) is the source of truth: wpkget reads from it the exact zip names (`ProcessExplorer.zip`, `PSTools.zip`), the version and the publication date. The tracked version is `v<version>-<date>` (for example `v17.2-2026-10-15`), or only the date for pages without a version, so a re-published zip is detected as an update too. When a page links several zips (the Suite), all are listed by `show` and `--match` selects one.

- Zips are extracted whole by default (`all` is implied), because they bundle the x86, x64 and ARM64 builds with the help file and the EULA. `--name` asks for a single binary and turns that off.
- Only the current build is published: `get --tag` accepts the current `v<version>-<date>` and nothing older.
- The size of each zip is verified. Sysinternals publishes no checksum and wpkget does not verify the Authenticode signature of the executables.
- This relies on the layout of that markdown and on the `main` branch of a repository that is not wpkget's. If either changes, the command fails with `no download link found` or `no version or date found`. The same error appears for pages that are not downloadable tools (category pages) or whose tool was retired (`newsid`, `regmon`).

### AgileBits (1Password CLI)

AgileBits publishes its builds as zips on `cache.agilebits.com`, listed on the product history page `app-updates.agilebits.com/product_history/<CODE>`. Use `--provider agilebits` and the product code as the repo (`CLI2` is the 1Password CLI); the owner is ignored.

```
wpkget install -p agilebits agilebits/CLI2
wpkget show -p agilebits agilebits/CLI2
wpkget get -p agilebits --tag 2.41.1 agilebits/CLI2
```

```yaml
packages:
  - repo: agilebits/CLI2
    provider: agilebits
    version: 2.42.0
```

The tracked version is the one the page lists (`2.42.0`). `install` and `update` use the newest stable build: betas are never picked, but `get --tag 2.44.0-beta.01` fetches one on request, and any older listed version can be fetched by tag.

- The binary is installed as `op` (the zip holds `op` and `op.sig`), not as `CLI2`; `--name` overrides it.
- The size of each zip is verified. wpkget does not verify the `op.sig` signature, and the page publishes no checksum.
- `min_release_age` does not apply to this provider.
- Zips are unpacked without their Unix permission bits, so on Linux and macOS the `op` binary is not detected (`no executable binary found in archive`). It works on Windows, which is wpkget's primary target.

### Herdr

Herdr publishes a manifest per product, `releases.herdr.dev/<product>/latest.json`, with the newest version and one download URL and SHA-256 per platform. Use `--provider herdr` and `app` or `core` as the repo (`herdr/app`, `herdr/core`); the owner is ignored.

```
wpkget install -p herdr herdr/app
wpkget install -p herdr herdr/core
wpkget show -p herdr herdr/core
```

```yaml
packages:
  - repo: herdr/app
    provider: herdr
    version: 0.1.16
```

- `app` is installed as `herdr-app` (the repo name alone would be `app`); `--name` overrides it. `core` keeps its own name, `herdr-core`, unless `--name` is given.
- The SHA-256 of the manifest is verified on download.
- `core` needs `conpty/` (`conpty.dll`, `OpenConsole.exe`) next to the executable, so it is always installed whole (`--all` is implied) and `--name` renames the executable instead of narrowing the install: `wpkget install -p herdr herdr/core --name hc` installs `hc.exe` plus `conpty/`. The licence and notice files are left out by `exclude_from_all`.
- The manifest only describes the latest build, so `get --tag` works only for that version, and `min_release_age` does not apply.
- `app` declares a minimum `core` version (`core_min`), which wpkget does not check.

### GitLab

The repo argument selects the provider:

| Argument | Provider |
|----------|----------|
| `owner/repo` | GitHub (default) |
| `owner/repo --provider gitlab` | gitlab.com |
| `https://github.com/owner/repo` | GitHub |
| `https://gitlab.com/group/project` | gitlab.com |
| `https://<host>/group/subgroup/project` | self-hosted GitLab (`<host>` must be listed in `gitlab_hosts`) |

Self-hosted instances are declared in `config.yaml`. URLs for any other host are rejected, so a token can never be sent to an unexpected server.

```yaml
gitlab_hosts:
  git.example.com:
    prefix: /gitlab                # only if GitLab is served under a subpath
    token_env: GITLAB_TOKEN_EXAMPLE  # environment variable holding the token
    token_pass: gitlab/example     # or a pass/winpass entry (first line is used)
    ca_file: ${EXAMPLE_CA_FILE}    # extra PEM CA bundle; $VAR / ${VAR} are expanded
    skip_verify: false             # disable TLS verification (insecure, prefer ca_file)
pass_cmd: winpass                  # defaults to winpass on Windows, pass elsewhere
```

| Key | Description |
|-----|-------------|
| `prefix` | URL path under which GitLab is served (e.g. `/gitlab`). Empty for root installs. |
| `token_env` | Name of an environment variable with the access token. Checked first. |
| `token_pass` | `pass`-compatible entry; `<pass_cmd> show <entry>` is run and the first line is used. Used when `token_env` is empty or unset. |
| `ca_file` | PEM bundle trusted in addition to the system roots. When empty, the `WPKGET_CA_FILE` environment variable is used. |
| `skip_verify` | Skips TLS certificate verification for this host and logs a warning. |

Notes:

- The token is only sent to the host it is configured for, and is dropped on redirects to a different host.
- For `gitlab.com` the `GITLAB_TOKEN` environment variable is used (unless `gitlab.com` is also listed in `gitlab_hosts`). It is never sent to self-hosted instances.
- Instances are reached over HTTPS only.
- The tracked package is identified by `repo`, so the same `group/project` on two different hosts cannot be tracked at once.

### GitHub remote

Where `api.github.com` is not reachable but a generic proxy of `https://github.com/` is (for example an Artifactory generic remote whose *Remote Repository URL* is `https://github.com/`), set `github_remote` to the proxy's base URL:

```yaml
github_remote: https://artifactory.example.com/artifactory/github-generic-remote
```

All GitHub lookups and downloads then go through it. Because such a proxy only serves files, not the API:

- The latest release is the first entry of `<repo>/releases.atom`, so it may be a pre-release.
- Assets are listed from `<repo>/releases/expanded_assets/<tag>`, which is HTML and not a stable API.
- No size or SHA-256 digest is available, so downloads are **not verified**.
- `GITHUB_TOKEN` is not sent to the remote.
- The proxy may cache the feed, so a very recent release can take a while to appear.

If the proxy serves a stale `releases.atom`, set `github_remote_download_only: true` (requires `github_remote`). Releases are then looked up on `api.github.com` (so `GITHUB_TOKEN`/`github.token_*` apply, pre-releases are skipped and `min_release_age` uses the real publication date), and only the asset downloads go through the proxy. Size and SHA-256 digest come from the API, so downloads stay verified. `api.github.com` must be reachable.

GitLab is not covered: its API uses nested paths that a generic remote cannot cache (`Parent api/v4/projects must be a folder`).

### Get the download URL for a repository

Print the resolved download URL without downloading anything.

```
wpkget url <repo> [...]
         [--provider <p>]     source provider: github (default), gitlab, sysinternals, agilebits or herdr
```

### Show package details

Print the provider, latest release, tracking status (version, per-package options, pinned) and every release asset with its download URL. Useful to pick a `--match` pattern.

```
wpkget show <repo> [...]
         [--provider <p>]     source provider: github (default), gitlab, sysinternals, agilebits or herdr
```

Example output:

```
repo:     junegunn/fzf
provider: github
latest:   v0.57.0
tracked: v0.56.0 (update available)

assets (12):
  fzf-0.57.0-windows_amd64.zip  https://github.com/junegunn/fzf/releases/download/...
```

### Update packages

Check all tracked packages for new releases and install the newer ones. The package list is saved after each package, so an interrupted run keeps what was already updated.

```
wpkget update [<repo> ...]
```

If a newer version is found the full install process runs automatically (download, decompress, move, delete).

`update` never downgrades: if the resolved tag is confidently older than the installed one (dotted numeric tags such as `v10.5.0` vs `v10.5.2`), the installed version is kept and a warning is shown, which usually means a proxy or mirror is serving stale data. Tags that cannot be ordered (e.g. `nightly`) are not blocked. To go back on purpose, download the older release with `wpkget get <repo> --tag <tag>`.

Pass one or more repos to update only those. They must already be tracked (a plain `owner/repo` or a full URL; a URL must also match the tracked host). Untracked repos are reported and the exit code is 1; pinned packages (`keep_version`) are still skipped.

### Check for available updates (without installing)

Show the latest available version for each tracked package without downloading anything.

```
wpkget check
```

### Export the tracked packages

`export` writes the tracked packages as a list file, the format read by `install -r`, so a setup can be moved to another machine.

```
wpkget export [-o <file>]
```

Without `-o` the list goes to stdout; with `-o` the file must not exist yet. On the other machine:

```
wpkget export -o tools.txt
wpkget install -r tools.txt
```

The list carries the repo (`repo:alias` included), the provider, `--name`, `--match` and `--all`. Versions are not exported: the new machine installs the latest release, subject to `min_release_age`. Self-hosted GitLab packages are written as URLs, so the new machine needs the same `gitlab_hosts` in its `config.yaml`; a package with both an alias and a self-hosted host is skipped. Settings a list line cannot express (`bin_dir`, `keep_version`, `prefer_zip`, `exclude_from_all` and the per-package `min_release_age`) are dropped, with one warning per package on stderr.

### List tracked packages

```
wpkget list [-v]
```

Output shows each tracked package with its provider (`github` when none is recorded) and its currently installed version.
Pass `-v` to also show the resolved download URL.

### Manage the config file

```
wpkget config open [packages]   open the file for editing
wpkget config path [packages]   print the file path
wpkget config check             validate the config
wpkget config show              print the loaded config
```

`open` launches `$VISUAL`, then `$EDITOR` (arguments and double quotes are supported, e.g. `EDITOR="code -w"`), on every platform. When neither is set it falls back to the OS default handler (the file association on Windows, `open` on macOS, `xdg-open` on Linux). The file is created with defaults if it does not exist yet. GUI editors that return immediately (such as `code` without `-w`) are fine: wpkget just waits for the process to exit.

The optional `packages` argument of `open` and `path` targets `packages.yaml` instead of `config.yaml`.

`check` parses the config in strict mode, so a misspelled key (e.g. `gitlab_host`) is reported instead of being silently ignored, and then verifies every `gitlab_hosts` entry offline: the `ca_file` must be a readable PEM bundle and a configured `token_pass` entry must be retrievable (this runs `pass_cmd`, which may prompt for a passphrase). Token values are never printed. It exits with code 1 if anything is wrong, and does not create the config file if it is missing.

`show` prints the config as loaded (file values over defaults) with `zipdown_token` masked. It does not apply `--bin-dir` or `--user-agent` overrides.

### Remove a package from tracking

```
wpkget remove <user/repo>
```

> This removes the entry from the local package list but does **not** delete the binary.

## Package list

wpkget maintains a package list in `packages.yaml`, stored next to the effective config file (by default `%APPDATA%\wpkget\packages.yaml` on Windows). `wpkget config path packages` prints the location.

```yaml
packages:
  - repo: junegunn/fzf
    version: "0.57.0"
  - repo: cli/cli
    version: "2.68.1"
  - repo: BurntSushi/ripgrep
    version: "14.1.1"
    match: "*windows-msvc*.zip"
  - repo: neovim/neovim
    version: "v0.10.4"
    binary_name: nvim
    all: true
  - repo: someuser/sometool
    version: "1.0.0"
    bin_dir: "D:\\custom\\path"
  - repo: group/subgroup/project
    provider: gitlab
    host: git.example.com        # omitted for github.com and gitlab.com
    version: "v1.2.3"
  - repo: sysinternals/process-explorer
    provider: sysinternals
    version: v17.2-2026-10-15
  - repo: someuser/sometool
    version: "1.0.0"
    min_release_age: 168h        # this package waits a week (see "Minimum release age")
```

The file is updated automatically after each successful install or update.

### Excluding files from --all

`--all` copies the whole archive into the bin dir, including licences and readmes. `exclude_from_all` lists what to leave out, in `config.yaml` (global) and per package in `packages.yaml` (which replaces the global list, it does not extend it):

```yaml
exclude_from_all: ["LICENSE*", "README*", "COPYING*", "NOTICE*", "THIRD-PARTY-NOTICES*"]   # the default
```

```yaml
packages:
  - repo: someuser/sometool
    version: "1.0.0"
    all: true
    exclude_from_all: ["*.md", "docs"]   # [] copies everything
```

Patterns are case-insensitive globs. One without `/` is compared with the name of every path component, so `LICENSE*` skips licence files at any depth and a match on a directory skips everything inside it. One with `/` is compared with the path from the archive root (`conpty/x64`). A malformed pattern fails the install. It applies to `install`, `update` and `get --all`.

With `--all`, `--name` renames the main executable (the one wpkget would pick without `--all`) and copies the rest. If `exclude_from_all` would skip that executable, or the archive has none, the install fails instead of leaving it out. For `sysinternals`, which is installed whole by default, `--name` on its own still means "install only this binary" (as before); with an explicit `--all` it renames instead.

### Minimum release age

A freshly published release may be a compromised one that nobody has noticed yet. With `min_release_age`, wpkget only installs or updates to a release that has been published for at least that long, and picks the newest release old enough instead of the latest:

```yaml
min_release_age: 48h   # config.yaml; "0" or empty disables it
```

The value is a Go duration (`48h`, `90m`); days are not supported, use `48h` for two days. The setting can be given at three levels, the most specific wins: `--min-age` for one run (`--min-age 0` disables it), `min_release_age` on a package in `packages.yaml` (`"0"` exempts that package), and the global `min_release_age`. It applies to `install`, `update`, `check`, `get` (without `--tag`), `url` and `list -v`. An explicit `--tag` is never delayed. `install --min-age` is not stored in `packages.yaml`; edit the file to set it per package.

Behavior to be aware of:

- If the installed release is already newer than the minimum age allows (for example after `install --min-age 0`), `update` keeps it instead of downgrading.
- If no recent release is old enough, the command fails and says how old the newest one is. Only the 30 newest releases are inspected.
- Drafts and pre-releases are ignored. A release without a known publication date is never eligible.
- Through a `github_remote` the age comes from the `updated` time of the Atom feed, which moves forward if a release is edited. That can only delay a release, never make it look older.
- The `sysinternals` and `agilebits` providers do not apply the minimum age: the first has no release history, the second does not read the publication dates.
- `show` still prints the latest release, not the eligible one.

This is a mitigation, not a guarantee. It only helps if a malicious release is noticed and withdrawn within the window, and it does not protect against assets being swapped on an old release, because that does not change its publication date.

## Flags

| Flag | Description |
|------|-------------|
| `--config <path>` | Path to config file |
| `--bin-dir <path>` | Override destination directory (global or per-package when used with `install`) |
| `--user-agent <ua>` | Override User-Agent header for HTTP requests |
| `--dry-run` | Resolve and print what would be done without doing it |
| `--verbose` | Enable verbose output |
| `--debug` | Print step-by-step diagnostic output |
| `--debug-http` | Dump outgoing HTTP requests and response bodies |
| `--modern` / `--no-modern` | Force the modern terminal output on or off for this run. Overrides `modern_term` |
| `--quiet`, `-q` | Modern output only: hide up-to-date and pinned packages (the summary still counts them) |
| `--progress <mode>` | Download progress bar: `auto` (default), `always` or `never`. Overrides the `progress` config key |
| `--min-age <duration>` | Only use releases published at least this long ago, e.g. `48h`; `0` disables it. Overrides `min_release_age` (see [Minimum release age](#minimum-release-age)) |

### Download behavior

Before each download wpkget prints `downloading <asset> from <host>` and, until the first byte arrives, a live `waiting for server... Ns` counter (same visibility rules as the progress bar below). This matters behind proxies that buffer the whole file before forwarding it, where the wait can last over a minute.

There is no overall download timeout, so large files over slow links work. Two limits apply instead: 10 minutes to receive the response headers, and 2 minutes without receiving any data once the body has started.

When the provider publishes the asset size (GitHub does) wpkget checks that the downloaded file has exactly that size, and it also checks the SHA-256 when the API reports a `digest`. A mismatch aborts the install with a message such as `size mismatch … (the download was truncated or modified in transit)`. Nothing is checked for assets whose size or digest is not reported (GitLab release links, and downloads routed through zipdown).

Some proxies treat unknown clients differently, for example by trickling a partial file while it is scanned. wpkget identifies itself with the `user_agent` setting (default `wpkget`), which a proxy rule can match.

### Modern output

With `modern_term: true` in the config (or `--modern` for one run), `install` and `update` print a colored, column-aligned report instead of one plain line per package:

```
 ⟳ wpkget · d:\CustomTools\bin

 ✓ deese/tfdown                          v1.3.0
 ✓ burntsushi/ripgrep                    15.2.0
 ▲ google-antigravity/antigravity-cli    1.4.8     → 1.4.10      60.2 MiB    0.7s
 ▲ ipinfo/cli                            3.3.2     → 3.3.4        5.2 MiB    0.1s
 • neovim/neovim                         v0.10.4   pinned
 ✗ foo/bar
     timeout

 ──────────────────────────────────────────────
 ▲ 2 updated  ✓ 2 up to date  • 1 pinned  ✗ 1 errors   65.4 MiB · 0.8s
```

Rows are printed as each package finishes, so a long `update` shows progress and an interrupted one still shows what was done. While a download runs, a single live line shows `waiting for server... Ns` until the first byte arrives and then a bar (`████████░░░░  64%  149.5/233.6 MiB`); it is erased when the row is printed. Version tags are shown without their prefix (`ipinfo-3.3.2` becomes `3.3.2`); `packages.yaml` keeps the full tag.

Colors: green for up to date and new versions, yellow for updates, red for old versions and errors, gray for secondary text. Rules:

- It is used only when stdout is a terminal. If it is not (a file, a pipe), the classic output is kept so logs stay stable. `--modern` skips that detection, which is needed in terminals Go cannot recognize, such as Git Bash (mintty).
- `NO_COLOR` removes the colors but keeps the layout.
- Unicode icons are used by default. On a Windows console that is neither Windows Terminal nor an xterm-like emulator, or with `WPKGET_ASCII=1`, ASCII icons (`+ ^ x`) are used.
- With `--verbose`, `--debug`, `--debug-http` or `--progress never` the live line is not drawn (the rows and summary still are).
- `check`, `list`, `show` and the other commands keep the classic output.

### Progress bar

This section describes the classic bar, used when the modern output is off.

Downloads draw a one-line progress bar on stderr:

```
winpass_windows_amd64.zip  [##########----------]  50%  2.0/4.0 MiB  1.0 MiB/s
```

When the server does not report the size, only the counters are shown. When the download ends the line is replaced by a summary with the total size and elapsed time.

In `auto` mode the bar is drawn only when stderr is a terminal, so logs and pipes stay clean, and it is hidden while `--verbose`, `--debug` or `--debug-http` are active because their output shares stderr. Terminals that Go cannot recognize as such, notably Git Bash (mintty), need `--progress always` (or `progress: always` in the config). Set `progress: never` in the config to turn it off permanently. Downloads routed through the zipdown service are not shown.

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | General error |
| 2 | Asset not found for the repository |
| 3 | Network or API error |
