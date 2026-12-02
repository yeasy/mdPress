# CLI Commands Reference

This page summarizes the commands and flags exposed by the current CLI.

## Global Flags

| Flag | Default | Purpose |
| --- | --- | --- |
| `--config <path>` | `book.yaml` | Config file for local projects. |
| `--cache-dir <path>` | OS default | Override the cache directory. |
| `--no-cache` | off | Disable runtime caches. |
| `-v, --verbose` | off | Show verbose logs. |
| `-q, --quiet` | off | Print errors only. |
| `--version` | - | Print the version number. |

`--config` is used for local projects. When you pass a GitHub URL as the source, mdPress uses the config file inside the fetched repository.

## Core Commands

### `build`

```bash
mdpress build [source] [flags]
```

Build documents from the current directory, a local directory, or a GitHub URL.

Key flags:

- `-f, --format` accepts comma-separated formats such as `pdf,html,epub` or `all`.
- `--branch` selects the branch of a GitHub source; it is rejected without one.
- `--subdir` names the book's directory inside the source (the current directory when no source is given). It must exist and stay inside the source.
- `-o, --output` sets the output target: an existing directory (or a path with a trailing slash) receives the files, and site pages are written into it directly; any other path acts as a filename base (`manual.pdf`, `manual.html`, `manual_site/`). When `site` is the only requested format, the path is used as the site directory as-is (`--format site -o ./dist` writes `dist/index.html`). Without `--output`, the site format goes to `_book/` under the project directory.
- `--plan` lists the resolved artifact paths and exits. For example, `mdpress build --format html,epub,site --output release/manual --plan` shows the filenames and site entry point before export.
- `--summary` loads chapters from a specific `SUMMARY.md`.
- `--allow-plugins` executes plugins declared by a remote project's `book.yaml` (they are skipped by default because plugins are arbitrary executables; local projects always run plugins).

Interrupting a build (Ctrl+C) stops it at the next stage boundary and exits with status 130. Formats that had already finished are kept and listed; a file the interrupted build had only partly written is removed.

### `serve`

```bash
mdpress serve [source] [flags]
```

Start the live preview server.

It accepts the current directory, a local directory, or a GitHub URL.

Key flags:

- `--host` sets the listen address.
- `--port` sets the listen port.
- `-o, --output` sets the preview output directory (default `_book/`).
- `--open` opens the browser automatically.
- `--summary` loads chapters from a specific `SUMMARY.md`.
- `--branch` selects the branch of a GitHub source; it is rejected without one.
- `--subdir` names the book's directory inside the source (the current directory when no source is given). It must exist and stay inside the source.
- `--allow-plugins` executes plugins declared by a remote project's `book.yaml`.

### `init`

```bash
mdpress init [directory] [-i]
```

Scan Markdown files and generate `book.yaml`. Use `-i, --interactive` to answer prompts for title, author, language, and theme.

### `quickstart`

```bash
mdpress quickstart [directory] [--lang en-US|zh-CN] [--force]
```

Create a sample project. Use `--lang zh-CN` for a Chinese sample. The default is English (`en-US`). `--force` allows scaffolding into a non-empty directory (existing files are never overwritten).

### `validate`

```bash
mdpress validate [directory] [flags]
```

Validate config, referenced files, images, chapter links and in-page anchors. It also
reports Markdown files no chapter list includes, and a file listed as more than one
chapter.

| Flag | Default | Purpose |
| --- | --- | --- |
| `--report <path>` | — | Write a validation report to a `.json` or `.md` file |
| `--strict` | off | Exit non-zero when any warning is reported, not just an error |

Without `--strict` only errors fail the run, so warnings — a duplicate chapter entry, an
unknown config key — exit 0. Use `--strict` when validate is a CI gate:

```bash
mdpress validate --strict
```

### `config show`

```bash
mdpress config show [directory] [flags]
```

Print the configuration a build of this project would use: the `book.yaml` settings after
defaults have been applied (or what auto-discovery inferred when there is no `book.yaml`),
plus a `resolved` section naming the config file that was loaded, where the theme came
from, the typography renderers receive after style overrides, and the file each requested
format would be written to.

This is the command for "I set it and nothing happened".

| Flag | Default | Purpose |
| --- | --- | --- |
| `-f, --format <yaml\|json>` | `yaml` | Output encoding |

```bash
mdpress config show
mdpress config show ./my-book
mdpress config show --config release.yaml

# Scripting
mdpress config show --format json | jq -r .style.theme
mdpress config show --format json | jq -r .resolved.artifacts.pdf
```

### `cache info` / `cache clear`

```bash
mdpress cache info
mdpress cache clear
```

mdPress caches parsed chapters and other build intermediates so unchanged chapters are not
re-rendered. `cache info` prints the location, entry count and size without creating or
changing anything; `cache clear` deletes the cached entries. Entries unused for two weeks
are pruned automatically, so this is for reclaiming space now or forcing a fully cold
rebuild.

The location is `--cache-dir` or `MDPRESS_CACHE_DIR`; `--no-cache` bypasses the cache for a
single command without deleting anything.

`cache clear` only deletes what mdPress created: its own subdirectories (`parsed-chapters/`,
`images/`, `chrome-runtime/`, rendered `plantuml/` and `mermaid/` diagrams, `pdf-toc-pages/`), then the cache directory itself once it is empty. If the
directory is not tagged as an mdPress cache (a `CACHEDIR.TAG` file naming mdPress) and holds
anything else (for example `--cache-dir .` inside a book project, or a shared directory such
as `~/.cache`), nothing is deleted and the command exits with an error. Point the cache at a
directory of its own.

## doctor

Check environment and system readiness.

```bash
mdpress doctor [directory] [flags]
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `-r, --report <path>` | — | Write diagnostic report to a `.json` or `.md` file |
| `--strict` | off | Exit non-zero when any error-level check fails (useful as a CI gate) |

```bash
# Check environment
mdpress doctor

# Generate a JSON report
mdpress doctor --report report.json

# Fail the CI job on error-level findings
mdpress doctor --strict

# Check a specific project
mdpress doctor ./docs
```

Checks: platform/OS, Go installation, Chrome/Chromium and Typst availability, CJK fonts, git, network, disk space, cache directory, declared plugins, config validity, chapter and image references.

See [doctor.md](../troubleshooting/doctor.md) for details.

## upgrade

Check for and install a new version of mdpress.

```bash
mdpress upgrade [flags]
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `--check` | off | Only check for updates, do not install |
| `--force` | off | Replace the binary even when a package manager or container image owns it |
| `--skip-checksum` | off | Skip checksum and signature verification of the download (not recommended) |
| `-v, --verbose` | off | Enable verbose output |
| `-q, --quiet` | off | Print errors only |

```bash
# Check for updates without installing
mdpress upgrade --check

# Install the latest version
mdpress upgrade

# Verify the upgrade
mdpress --version
```

Features: automatic platform detection, backup and restore, semantic version comparison, progress feedback. Supports Linux, macOS, and Windows on x86_64 and ARM64.

**Managed installs.** When mdpress belongs to a package manager, `upgrade` leaves it alone and
prints the command that upgrades it instead: `brew upgrade --cask yeasy/tap/mdpress-cli` for Homebrew,
`go install github.com/yeasy/mdpress@latest` for `go install`, the `apt`/`rpm`/`apk` command
for the release's `.deb`/`.rpm`/`.apk` packages (anything in `/usr/bin` on Linux), and
`docker pull` inside the mdpress container image. `--force` replaces the binary anyway.
A symlinked install (such as `~/bin/mdpress` pointing into a versioned directory) keeps its
link; the file it points to is the one replaced.

**Verification.** The download is checked against the release's `checksums.txt`. If
[cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is on `PATH`, the
signature on `checksums.txt` is verified too, and the upgrade is refused if it is missing or
was not made by the mdpress release workflow. Without cosign, `upgrade` prints the command to
verify it yourself:

```bash
cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/vX.Y.Z \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt
```

**Windows.** A running program cannot be deleted on Windows, so the previous binary is kept
as `mdpress.exe.old` and removed the next time `mdpress upgrade` runs.

## migrate

Convert a GitBook or HonKit project to mdPress.

```bash
mdpress migrate [directory]
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `--dry-run` | off | Preview changes without writing files |
| `--force` | off | Overwrite existing `book.yaml` instead of skipping |

```bash
# Migrate a GitBook project
mdpress migrate ./gitbook-project
```

Git Sync projects retain their `.gitbook.yaml` content root and navigation. Legacy projects can convert `book.json` to `book.yaml`. The command rewrites supported GitBook tags in Markdown and backs up modified files as `.bak`. Use `--dry-run` to preview changes.

## themes

Manage themes and view theme information.

```bash
mdpress themes <subcommand>
```

### `themes list`

List available themes.

```bash
mdpress themes list
```

### `themes show`

Show theme details and configuration options.

```bash
mdpress themes show <theme-name>
```

### `themes preview`

Generate a preview of all built-in themes.

```bash
mdpress themes preview
# Output: themes-preview.html
```

Use `-o, --output <path>` to write the preview to a custom location:

```bash
mdpress themes preview --output custom-preview.html
```

## completion

Generate shell completion scripts.

```bash
mdpress completion <shell>
```

Supported shells: `bash`, `zsh`, `fish`, `powershell`.

```bash
# Bash (add to ~/.bashrc to make it permanent)
source <(mdpress completion bash)

# Zsh (add to ~/.zshrc to make it permanent)
source <(mdpress completion zsh)

# Fish
mdpress completion fish > ~/.config/fish/completions/mdpress.fish

# PowerShell
mdpress completion powershell >> $PROFILE
```

## version

Display mdPress version and build information.

```bash
mdpress version
mdpress --version
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `--json` | off | Print build information as JSON |

```bash
mdpress version --json | jq -r .version
```

The JSON object carries `version`, `commit`, `built_at`, `go_version`, `os` and `arch`.

## Environment Variables

### MDPRESS_CHROME_PATH

Path to the Chrome or Chromium binary:

```bash
export MDPRESS_CHROME_PATH=/usr/bin/chromium
mdpress build --format pdf
```

### MDPRESS_CACHE_DIR

Directory for the build cache; equivalent to `--cache-dir`. Useful in CI, where the cache
has to live somewhere the job can restore:

```bash
export MDPRESS_CACHE_DIR=.mdpress-cache
mdpress build --format site
```
