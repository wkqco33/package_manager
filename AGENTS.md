# AGENTS.md - ppm Development Guide

Development guide for all AI agents and developers working on the `ppm (Private Package Manager)` project.
If this document conflicts with the global rules (`~/.pi/agent/AGENTS.md`), this document takes precedence; anything not covered here follows the global rules.

---

## 1. Core Development Philosophy

- **Data schema in struct + pure functions**:
  - Define data schemas and types clearly with Go structs and organize logic around pure functions.
- **Performance First**:
  - Minimize unnecessary abstraction, memory copies, and temporary file creation.
  - Use streaming pipelines (`io.Reader`, `io.Writer`) for large downloads and archive processing. Paths that load a whole archive into memory (e.g. Ed25519 signature verification) are an optional feature; the default install path stays streaming.
- **Cross-platform support**:
  - Must support Linux, macOS, and Windows.
  - Always account for path separators (`filepath.Join`), binary extensions (`platform.ExecutableName`), and OS-specific standard config paths (`platform.GetPaths`).
  - Tests isolate home/cache/config paths with `t.Setenv` and mark OS differences (symlinks, file permissions) explicitly with `t.Skip`.
- **Structured errors**:
  - Do not `panic` recklessly; use `AppError` (code + wrapping) from `internal/apperr`.
  - Wrap all errors with context and print `[CODE] message` to stderr via `cmd.PrintError`.
  - Exit codes: `0` success, `2` invalid input (`CodeInvalidInput`), `1` all other errors (`cmd.ExitCode`).
- **Output channel rules**:
  - Use `internal/logger` (stderr) for human-readable status/success/warning/error messages, and `internal/ui` for color and progress indicators.
  - **stdout is exclusively for machine-readable data** (`--json` output, `ppm package` guide, full `config show`). Only these paths write directly to stdout via `fmt`/`encoding/json`.
  - Structured logs (`logger.Debug`) use `log/slog` key-value fields; never log tokens or secrets.

---

## 2. TDD (Test-Driven Development) Workflow

Write tests first, or together with the implementation, to verify every feature or bug fix.

### Three Development Phases (Red-Green-Refactor)
1. **Red (write a failing test)**:
   - Define requirements and the input/output contract, and first write a failing unit test (`*_test.go`).
2. **Green (pass with the minimum implementation)**:
   - Implement the simplest, most direct code that makes the test pass.
3. **Refactor (cleanup & performance tuning)**:
   - Improve performance and readability; avoid speculative abstraction.
   - Confirm the tests still pass.

### Test Writing Rules
- **Fast, independent tests**:
  - Unit tests must run in milliseconds without external network requests.
  - Isolate external dependencies (GitHub API, archive downloads, etc.) behind simple mock interfaces (`httptest.Server`, `MockFetcher`, `MockArchiver`).
- **Environment and filesystem isolation**:
  - Use `t.TempDir()` and `t.Setenv()` so tests never pollute the local environment.
  - Home-directory tests use the `setupTempHome`/`isolateTestHome` pattern to point OS-specific environment variables at a temporary directory.
- **Security paths are high-priority test targets**:
  - Always keep regression tests for checksum/signature verification, trusted-owner checks, archive path traversal/symlink/size limits, credential file permissions (`0600`), and `--atomic` rollback.
- **Use table-driven tests**:
  - Cover edge cases and error cases with standard Go table-driven tests (`map[string]struct` or slices).
- **Concurrent install path verification**:
  - With parallel installs via `PackageInstaller.Concurrency`, verify with tests that the failure list preserves input order and that `--atomic` rollback restores state even under concurrency.
- **Coverage floor**:
  - `task coverage:check` enforces total coverage of at least 65%. Reducing or deleting tests that breaks the floor fails the gate.
- **No assertion-free tests**:
  - Use `t.Skip` only to document OS constraints; do not write tests without assertions since they only raise coverage and guarantee nothing.
- **Race verification**:
  - Whenever concurrency logic is involved, prevent data races upfront with `task test-race`.

---

## 3. Project Structure

```
package_manager/
├── main.go             # Entry point: runs cmd.Run and returns the exit code
├── cmd/                # CLI commands and flag parsing (based on github.com/wkqco33/wcli)
│   ├── root.go         # Root command, global flags, command path validation, Run/ExitCode/PrintError
│   ├── install.go      # ppm install
│   ├── update.go       # ppm update
│   ├── uninstall.go    # ppm uninstall
│   ├── apps.go         # ppm apps (default app list)
│   ├── auth.go         # ppm auth login|status|logout
│   ├── cache.go        # ppm cache list|clean
│   ├── changelog.go    # ppm changelog
│   ├── clean.go        # ppm clean
│   ├── completion.go   # ppm completion
│   ├── config.go       # ppm config show|set
│   ├── confirm.go      # Destructive action confirmation (--yes/--no-input/TTY)
│   ├── doctor.go       # ppm doctor, ppm verify
│   ├── info.go         # ppm info
│   ├── init.go         # ppm init
│   ├── list.go         # ppm list
│   ├── lock.go         # ppm lock
│   ├── manifest.go     # ppm manifest validate
│   ├── outdated.go     # ppm outdated
│   ├── package.go      # ppm package (guide), init|validate
│   ├── package_sign.go # ppm package keygen|sign (Ed25519 signature and checksum generation)
│   ├── search.go       # ppm search
│   ├── self_update.go  # ppm self-update
│   └── version.go      # ppm version, --version
├── internal/           # Internal core packages
│   ├── app/            # Application service layer connecting CLI commands to core logic (install/uninstall/update/clean/apps)
│   ├── apperr/         # Structured error definitions (codes) and error wrapping
│   ├── apps/           # Default app list data
│   ├── archive/        # Streaming extraction for tar.gz, zip, raw binary; path/size validation; factory
│   ├── auth/           # Token resolution precedence, credential store (keyring + 0600 file fallback), OAuth Device Flow
│   ├── config/         # config.yaml loading, creation, secure permission checks
│   ├── lockfile/       # ppm.lock file management
│   ├── logger/         # User messages (stderr) and slog-based debug logging
│   ├── manifest/       # ppm.json manifest validation
│   ├── pkg/            # Package model, dependency resolution (constraints/version pinning), install/uninstall, checksum/signature verification and generation
│   ├── platform/       # OS/Arch detection and cross-platform standard path computation
│   ├── registry/       # GitHub API and external registry metadata/download client
│   ├── ui/             # CLI terminal color and progress display
│   └── version/        # Version/platform metadata
├── Taskfile.yml        # Build, test, lint, coverage-floor tasks (`task verify` runs the full gate)
├── go.mod / go.sum     # Go module dependencies
├── config.yaml.example # Example config.yaml keys
├── README.md           # Project overview and user guide
├── CONTRIBUTING.md     # Contribution process
├── PACKAGE_GUIDE.md    # Package publishing guide (embedded in the binary)
└── .github/workflows/  # CI (gofmt/vet/test/race/coverage floor/build) and release workflows
```

---

## 4. Build and Verification Commands

Run the `task` commands below after every change to verify code quality.

| Command | Description |
| :--- | :--- |
| `task verify` | **Full verification gate** (`fmt:check`, `lint`, `test`, `test-race`, `coverage:check`, `build`) |
| `task test` | Run all unit tests (`go test -v -count=1 ./...`) |
| `task test-race` | Data race detection tests (`go test -race -count=1 ./...`) |
| `task lint` | Static analysis (`go vet ./...`) |
| `task fmt:check` | `gofmt -l .` check (fails if it prints anything) |
| `task fmt` | Format Go code (`go fmt ./...`) |
| `task coverage` | Per-package test coverage |
| `task coverage:check` | Total coverage floor check (default 65%, tunable via `COVERAGE_MIN`) |
| `task build` | Local optimized binary build (`-s -w` ldflags) |
| `task build-all` | Multi-platform binary build (Linux, macOS, Windows) |

- In sessions with the pi helper loaded, prefer `go_validation_bundle`; if no host SDK is available, fall back to the container gate (`container_gate` or `condev-runner`).
- A run with zero tests executed or all tests skipped is not a pass.

---

## 5. Language and Notation Rules

- **Docs, commits, release notes**: Korean. (`README.md`, `CHANGELOG.md`, `PACKAGE_GUIDE.md`, PR body)
- **Commit messages**: English Conventional Commits prefix + Korean summary. Example: `fix(pkg): 서명 검증 후 아카이브 오프셋 복원`
- **Code, identifiers, comments, log messages**: English. (including `logger.Debug`, `fmt.Errorf` in `internal/pkg`, test names and test comments)
- **CLI user-facing strings**: Korean. (`Short`/`Long` descriptions, user messages from `logger.Info`/`Success`/`Warn`/`Error`, help, confirmation prompts)
- When notation rules overlap, use the principle "human-readable CLI output is Korean; developer-facing code, comments, and logs are English".

---

## 6. Agent Working Guidelines

1. **Proceed in small steps**:
   - Do not make large changes at once; implement and verify package/feature by package/feature.
2. **Verification is mandatory**:
   - After code changes, run `task verify` (or `go_validation_bundle`) to confirm format, lint, tests, race, and build.
   - Do not say "done/fixed/passed" without running verification.
3. **File size**:
   - Split files by responsibility before they exceed 400-500 lines. Examples: `internal/registry/` is split into `github.go` (client/HTTP), `github_release.go` (release/search/tag lookup), `github_assets.go` (asset selection/sidecar/owner trust), `github_download.go` (downloads); `internal/pkg/` is split into `package.go` (model/interfaces/removal/listing), `install.go` (install pipeline), `dependencies.go` (dependency resolution/version pinning/constraints), `verify.go` (checksum/signature verification), `sign.go` (signature/checksum generation), `sourcebuild.go` (source build fallback). Put new features in the matching responsibility file.
4. **No global mutable state**:
   - Do not keep state in package-level `var`. Inject dependencies through struct fields and pass test doubles via constructors/fields.
   - Do not create new unavoidable globals (`cmd` command registration variables, output settings like `ui.ColorEnabled`); follow existing patterns.
5. **Documentation synchronization**:
   - When adding/changing CLI commands, flags, or config keys, update `README.md`, `config.yaml.example`, and this document in the same change.
   - Add release notes to `CHANGELOG.md` with version and date, keeping version numbers monotonically increasing.
6. **Consistent documentation and communication**:
   - Write all docs and explanations in concise, clear **Korean**.
   - Avoid unnecessary modifiers or verbose explanations; convey only the essentials.
