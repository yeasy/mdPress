# Contributing Guide

[中文版](CONTRIBUTING_zh.md)

Thank you for your interest in mdPress! We welcome all forms of contribution.

## How to Contribute

### Reporting Bugs

If you find a bug, please file an issue on [GitHub Issues](https://github.com/yeasy/mdpress/issues) with:

- OS and version
- Go version (`go version`)
- Chrome/Chromium version
- mdPress version (`mdpress --version`)
- Steps to reproduce (ideally with a minimal `book.yaml` and Markdown files)
- Expected vs. actual behavior
- Relevant logs (use `--verbose` for detailed output)

### Feature Requests

Feature suggestions are welcome. Please describe in the issue:

- The problem you want to solve
- Your proposed solution
- Possible alternatives
- Which version this feature fits into (see [ROADMAP](docs/ROADMAP.md))

### Submitting Code

1. Fork the repository
2. Create a feature branch: `git checkout -b feature/my-feature`
3. Install pre-commit hooks: `make hooks`
4. Write code and add tests
5. Commit changes: `git commit -m "feat: add new feature"`
   The pre-commit hook runs a gofmt check, go vet, golangci-lint (if installed),
   build, and fast tests. Install the pinned linter version with:
   `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.12.2`
6. Push the branch: `git push origin feature/my-feature`
7. Open a Pull Request describing your changes and motivation

## Development Setup

### Prerequisites

- Go 1.26.0 or later: the `go` line in `go.mod`, which CI and the installation guide use too. With the default `GOTOOLCHAIN=auto`, the go command builds this repository with the `toolchain` version pinned in `go.mod` and downloads it if needed
- Chrome or Chromium browser (for PDF generation tests)
- GNU Make
- (Optional) [golangci-lint](https://golangci-lint.run/) for linting

### Setup Steps

```bash
# 1. Clone the repo
git clone https://github.com/yeasy/mdpress.git
cd mdpress

# 2. Build
make build

# 3. Run tests
make test

# 4. Run example to verify build
make example
```

### Common Development Commands

```bash
make build      # Build binary to bin/mdpress
make test       # Run all tests (with race detection)
make check      # Run fmt + lint + build + fast tests (pre-commit gate)
make test-full  # Every Go test, browser tests included, in parallel
make check-macos # The Mac app's workflow checks (needs a Mac with Xcode)
make assets     # Minify the web scripts after changing one (needs Node; see scripts/minify-web-assets.mjs)
make lint       # Static analysis (go vet + golangci-lint)
make fmt        # Format code (gofmt)
make coverage   # Generate test coverage report (coverage.html)
make clean      # Clean build artifacts
make example    # Build example PDF using examples/
```

`make check`, `make test-full` and `make check-macos` run only what your change can affect: a result is reused until the code or files behind it change. While you work on one part, run its tests alone, such as `go test ./internal/output -run TestSitePages` or `scripts/check-macos.sh ReaderTurn`, and run the full set once before you commit. To run everything again, for example after an update of Chrome, use `scripts/test-full.sh -count=1` and `scripts/check-macos.sh --force`.

## Code Conventions

### Code Style

- Follow standard Go code style, use `gofmt` for formatting
- Line width should not exceed 120 characters (recommended)
- All exported functions, types, and methods must have documentation comments
- Comments should be in English for consistency

### Project Structure

| Directory | Purpose | Notes |
|-----------|---------|-------|
| `cmd/` | CLI commands (cobra) | Name files by function, no business logic |
| `internal/` | Internal packages, not exported | Each sub-package has a single responsibility |
| `pkg/utils/` | Shared utility functions | Pure utility functions with no business dependencies |
| `tests/` | Integration and e2e tests | Unit tests go in `_test.go` files within packages |
| `themes/` | Theme YAML configs | New themes must also update `internal/theme/builtin.go` |
| `examples/` | Example project files | Used for documentation and `make example` |

### Error Handling

- Use `fmt.Errorf("xxx: %w", err)` to wrap errors, preserving the call chain
- Return meaningful error messages to help users identify issues
- Avoid `panic` except for unrecoverable errors during initialization

### Logging

- Use standard library `log/slog` for logging
- `--verbose` mode outputs Debug level logs
- Normal mode only outputs Info level and above

## Commit Message Convention

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <description>

[optional body]

[optional footer]
```

Common types:

| type | Description |
|------|-------------|
| `feat` | New feature |
| `fix` | Bug fix |
| `docs` | Documentation changes |
| `style` | Code formatting (no logic changes) |
| `refactor` | Refactoring |
| `test` | Test-related changes |
| `chore` | Build/toolchain changes |
| `perf` | Performance improvements |

Example:

```
feat(config): add SUMMARY.md auto-discovery support

When chapters are not defined in book.yaml, automatically look for
SUMMARY.md in the same directory and parse chapter structure.

Closes #42
```

## Testing Requirements

### Unit Tests

- New features must include corresponding unit tests
- Test files go in the corresponding package directory with `_test.go` suffix
- Use Go's standard testing framework (`testing` package)
- Test function naming: `TestXxx_Description` (e.g., `TestParseConfig_EmptyChapters`)

### Test Coverage

- Core packages (config, markdown, renderer, toc, crossref) target ≥ 80% coverage
- New code should not lower existing coverage levels
- Run `make coverage` to view the coverage report
- Ubuntu CI reports Go coverage in the job summary and stores `coverage.txt` for seven days. For pull requests, pushes to main and manual runs on main, statement coverage may drop by at most one percentage point against the base. Changed lines in instrumented Go blocks target 70% coverage with a five-point tolerance. Manual runs on main compare against the first parent.
- The candidate must pass its own tests. On a cache miss, CI measures the exact base after the candidate passes. If the base tests fail, CI warns and uses their measured counts only when a separate run without tests confirms that every instrumented block is present. An incomplete profile stops the comparison and fails CI.

### Integration Tests

- Features involving multiple modules should have integration tests in `tests/`
- Integration tests should use test data in `tests/testdata/`

### End-to-End Tests

- Features involving CLI commands and file I/O should have e2e tests
- PDF generation tests can use build tags (e.g., `//go:build e2e`) to skip when Chromium is not available in CI

### Golden Tests

Golden tests are snapshot-based regression tests that capture the expected output of HTML generation. They help catch unintended changes to rendering output.

- **Run golden tests**: `go test ./tests/golden/...`
- **Update golden files**: `go test ./tests/golden/... -update`
- **When to update**: Only update golden files after intentional changes to HTML output (styling, structure, features). Golden files are stored in `tests/golden/testdata/golden/`
- **How they work**: Tests render markdown input to HTML, normalize volatile fields (dates), and compare against previously captured golden files. On first run, golden files are created and the test is skipped for manual review.

### Regression Testing with Real Samples

- Changes to GitBook compatibility, chapter links, TOC parsing, or multi-language features should be regression-tested against at least one real book sample
- Recommended samples: `docker_practice` (deep SUMMARY.md, images, chapter cross-links) and `learning_pickleball` (LANGS.md, bilingual directory behavior)
- Document any edge cases or limitations in README or ROADMAP rather than leaving them implicit in code

## PR Review Process

1. CI automatically runs tests and lint when a PR is created
2. At least one maintainer must approve the Code Review
3. All CI checks must pass
4. PR description should include: changes made, motivation, and testing approach
5. Breaking changes must be explicitly noted in the PR description

## Documentation Contributions

Keep the [English](docs/manual/en/SUMMARY.md) and [Chinese](docs/manual/zh/SUMMARY.md) editions in step. Put the instructions in the chapter where a reader will use them, and link to that chapter from the README or FAQ. For a new command option, update the command reference and try the example in a fresh project. Include the file or screen the reader should see. For architecture changes, update both editions of the architecture guide.

From the repository root, check the local links and command examples, then validate the chapter files and anchors in each language:

```sh
go test ./cmd -run TestDocumented
go run . validate --strict docs/manual/en
go run . validate --strict docs/manual/zh
```

## Release Checklist

Several files carry the version number or a release date and drift apart if they are not updated together. Before tagging a release, update all of them in one commit:

| File | What to update |
| --- | --- |
| `cmd/root.go` | `defaultVersion` |
| `CHANGELOG.md` | Move `[Unreleased]` entries under the new version heading with its date |
| `docs/ROADMAP.md`, `docs/ROADMAP_zh.md` | Mark the version released in the version overview, turn its "upcoming/planned" section into a released one, and refresh the `Updated:` line |
| `docs/ARCHITECTURE.md`, `docs/ARCHITECTURE_zh.md` | The `Version:` and `Updated:` header lines |

`make bump VERSION=x.y.z` rewrites these in one step. README downloads follow the latest published release automatically.

### Tagging and failed releases

- Tag a commit on `main` and push the tag (`git tag -a vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z`). Run the checks locally on that commit first: `make check`, the full `go test -race ./...` (which includes the browser tests that `make check` skips), and the browser tests on Linux when page layout changed. These local results decide the release. The Release workflow does not run the tests. Its last job, after everything is published, reports the CI results of that commit. If it fails, find out why: a job that got no runner only needs a re-run, and a real fault is fixed in the next patch version.
- Release builds are reproducible: binaries are built with `-trimpath`, and file times and the stamped build time come from the commit, so rebuilding a tag gives byte-identical archives.
- **Tags are never moved or re-pushed, and published assets are never replaced.** Users, package managers and mirrors may already have fetched and checksummed a version. If a release fails at any step, leave its tag where it is, fix the problem on `main`, and release the next patch version (a failed `v1.4.2` is followed by `v1.4.3`). Note the failed version in `CHANGELOG.md`.

## License

By contributing to mdPress, you agree that your contributions will be licensed under the [MIT License](LICENSE).
