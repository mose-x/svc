# Agents

## Code Hooks

Hook repository: `https://github.com/mose-x/code-hooks`

The hooks (pre-commit identity + lang fmt/lint, commit-msg message rules, pre-push branch + identity + tag validation) are the single source of truth; CI commit-lint is the backstop. Do not bypass with `--no-verify` unless a ref deletion/force-push is truly unavoidable (the hook can't process those — see Caveats below).

Key rules (full rules take precedence from the hook repo):
- Both commit author **and** committer emails must be on the allowlist (`602187256@qq.com`).
- Total commit message length must NOT exceed 200 characters.
- Conventional Commits format (`feat: ...`, `fix(scope): ...`, `docs: ...`, `test: ...`).
- Subject ASCII only, <=100 chars. No forbidden tokens (`co-authored by`, `trae agent`, etc.).
- Allowed push branch: `dev` only. `main` is protected, must go through PR.

## Branches

- `main` — release branch. A `vX.Y.Z` tag push triggers `build.yml` (6-platform build).
- `dev` — the only pushable working branch. `[allowed_branches]` in `hook-rules.conf` is `dev` only. No other branch can be pushed and `main` cannot be pushed directly.

## Unit Test Requirement

**All new code, bug fixes, and refactors MUST include unit tests. No exceptions.**

- Every new function, bug fix, or behavior change requires at least one test.
- Tests should cover: **happy path, edge cases, and error paths**.
- Go tests live alongside the code: `*_test.go` in the same package.
- Use `t.TempDir()` for filesystem-touching logic (fake SVC home via `config.Config{}.SetHomeDir(dir); cfg.SetSvcDir(dir)`); **never touch the real `~/.svc/` in tests**.
- Tests must be platform-aware where the code is (use `runtime.GOOS`/`runtime.GOARCH` for .exe vs bare-name, hardlink vs .cmd wrapper) so they pass on all 3 CI OSes (windows/macos/linux).
- Pure-logic functions (parsers, mappers, alias maps, version comparison) get pure-logic tests (no filesystem). Extract arch-dependent logic into pure functions taking `(goos, goarch string)` params so all 6 platform combos are testable on any host.
- Shell script changes require syntax checks (`bash -n`) at minimum; content-verification tests are encouraged.
- PRs without tests for their code changes will NOT be merged.

### Existing test locations

- SDK fetchers: `internal/sdk/*_test.go` (rust, dotnet, flutter, perl, php, android, jdk, nodejs, dart, endpoint)
- SDK layout: `internal/sdk/layout_test.go` — per-GOOS resolution and fallback, accessor copies, unknown SDK, and the guard that every fetcher delegates to the data
- SDK backends: `internal/sdk/backend_test.go` — backend kind parity fixtures (json-index, html-listing, regex-listing, github-releases, gcs-prefix-list, adoptium, android-repository), six-platform templates, custom-endpoint mirroring, error paths, backend validation, and the data-only-SDK registration proof
- Shim system: `internal/shim/shim_test.go` + `internal/shimmanager/manager_test.go` + `rcfile_unix_test.go`
- Install lifecycle: `internal/installer/*_test.go` (residual-dir filter, reinstall wait, fetcher locks, checksum, extractor failure)
- Import flows: `internal/importer/importer_test.go` (atomic copy, layout alignment, critical files)
- Storage/migration: `internal/storage/*_test.go`
- Updater: `internal/update/*_test.go` (script rendering, sha256, ParseAppInfo)
- Settings/proxy/helpers/pkgmgr/logmgr/wailsrt: `internal/<pkg>/*_test.go`
- Installer template: `internal/packaging/project_nsi_test.go`; root layout guard: `internal/packaging/repo_layout_test.go`
- RC file (Unix): `internal/shimmanager/rcfile_unix_test.go`
- Shared bootstrap: `internal/appcore/appcore_test.go`; the GUI/CLI drift guard is `internal/gui/app_startup_test.go`
- Operation lock: `internal/svclock/svclock_test.go`; windowless spawn: `internal/detach/*_test.go` including the `nospawn_guard_test.go` AST guard
- CLI shell: `internal/cli/*_test.go` — one `cmd_<group>_test.go` per command group, plus the output layer (`output_test.go`, `format_test.go`), progress (`progress_test.go`), exit codes (`exitcode_test.go`), options/mode/confirm and `root_test.go`
- CLI runtime and catalogs: `internal/cli/clirt/*_test.go`, `internal/cli/i18n/*_test.go` (`catalog_drift_test.go` pins the CLI reader to the frontend's `error.ts`)
- CLI/GUI parity guards: `internal/cli/output_guard_test.go` (wording shared with the GUI, no dead `cli` keys), `progress_guard_test.go` (progress text read back out of the TSX), `events_guard_test.go` (event names), `dispatch_test.go` (legacy dispatch + SDK name collisions), `cmd_import_test.go` (`TestNoCliCommandReachesForAFileDialog`)
- README/skill guards: `internal/cli/readme_test.go` + `internal/cli/skill_test.go` — the Homebrew install path, and the CLI chapter walked against the live command tree
- Contributor-docs guard: `internal/packaging/contributing_test.go` — the release runbook lives in both `CONTRIBUTING*.md` and stays out of the READMEs, the pair keeps the same shape, and each README links to its own language
- End-to-end suite: `e2e/` (behind `-tags e2e`; CI job `e2e (ubuntu|windows|macos)`) — compiles the real binary in `TestMain` and drives it as a child process against a throwaway HOME. This is where the cross-process bugs live: real shims, real rc edits, real argv[0] dispatch, real `svclock` contention. It found the `svc init` rc write gap (`.svc.rc` promised but only written on the first install). Unit tests inject those seams, so a bug that only shows up across a process boundary needs a case here.
- GUI facade: `internal/gui/*_test.go` — operation logging, assembly drift, the display-name surfaces (`displayname_test.go`)

## Documentation Layout

Four audiences, four places. Do not mix them, and never duplicate a fact across two of them:

- `README.md` + `README.ZH_CN.md` — people who **use** SVC and people who **build** it: features, install paths, the CLI chapter, data storage, dev prerequisites, self-update behavior. The two files stay structurally parallel, and `internal/cli/readme_test.go` walks the live command tree against both.
- `CONTRIBUTING.md` + `CONTRIBUTING.ZH_CN.md` — people who **change and ship** it: dev setup, the test / i18n / doc-parity rules, commit and PR rules, and the whole release runbook (tag → `build.yml` → assets → tap). Guarded by `internal/packaging/contributing_test.go`.
- `docs/` — one topic per file, for readers who need the depth (`docs/mdm-install.md`).
- `scripts/README.md` — local packaging, bilingual inside a single file.

**Maintainer release operations never go into the READMEs.** PR #224 deleted the `Release a New Version` section, the tap's daily-bump sentence and the "CI handles all six targets on tag push" sentence from both READMEs and moved them into CONTRIBUTING; `contributing_test.go` fails if `git tag` or `git push origin` comes back into a README. Product *behavior* (what the updater fetches, which assets it takes) stays in the READMEs — that is user-facing transparency, not runbook.

This file (`AGENTS.md`) is agent-facing and holds the mandatory workflow; `notes/` is gitignored and local to the machine.

## Command-Line Shell

### Root package layout (hard rule)

The root package holds **only** `main.go` (entry wiring), `i18n_embed.go` (go:embed glue) and `i18n_embed_test.go` (the guard for that glue). **Every other Go file lives under `internal/<pkg>`.** The embeds cannot move: `go:embed` only reaches files inside its own directory tree, and `frontend/` + `about.json` sit at the repo root. The Wails binding facade is `internal/gui` (package `gui`); the root embeds `about.json` and passes the bytes in. `internal/packaging/repo_layout_test.go` fails by name if a new `.go` file appears at the root — do not add exceptions without changing that guard and this rule together.

`svc` is one binary with two shells. `main.go` asks `cli.Dispatch(os.Args[1:], os.Args[0])` which one handles argv: the GUI is a desktop entry point only — a macOS `.app` bundle launch with no arguments, or the hidden `--gui` flag that desktop shortcuts pass (Linux `.desktop` Exec, Windows `.lnk` arguments). Bare `svc` in a terminal prints help (exit 0); `init` / `setup` / `version` / `-v` / `--version` keep their original pre-CLI code paths byte for byte, and everything else goes to the cobra tree. `dispatchFor(args, argv0, goos)` is the pure decision table; `dispatch_test.go` pins it.

- `internal/cli` — the cobra tree (`cmd_*.go`, one file per command group), the output layer, the progress renderers, the exit-code mapping and the op-lock wrapper.
- `internal/cli/clirt` — the runtime adapter (signals, quit) behind an interface, so the tree is testable without Wails.
- `internal/cli/i18n` — reads the GUI's own catalogs. The root package embeds `frontend/src/i18n/{zh,en}.json` (`i18n_embed.go`) and passes the bytes in, because only the root package can see `frontend/`.
- `internal/sdk` registry — `internal/sdk/registry.json` is the single source for SDK identity: id, display name, identity colour, category, default endpoint and the China mirror map. `catalog.go` embeds and validates it; `AllSdkTypes()`, `SdkDisplayName()`, `DefaultEndpoints()` and `ChinaMirrors()` read it, and `frontend/src/constants/sdk.ts` derives the GUI's maps from the same file (the same arrangement as the i18n catalogs, in the other direction: these are backend domain facts, so the file lives with the package that owns it and the frontend imports it). The concatenation of the categories IS the display order — there is no second list. `catalog_test.go` guards both directions: every `SdkType` constant has an entry, every entry has a fetcher, and the frontend keeps no second copy. The install layout is data too (`layout.go`): bin dirs, extra env vars, the verify command and archive stripping, each a per-GOOS map with a mandatory `default`, and the fetchers' four layout methods are one-line delegations to it. `layout_test.go` walks all three platforms on any host and pins every fetcher to the data. The global tool directories (`shimmanager/globaldirs.go`) are data too: the facts come from the registry, the shell rendering stays in shimmanager. The fetch-and-parse logic is becoming data too: `backend.go` implements a generic `VersionFetcher` over a `backend` spec (`json-index` for JSON feeds, `html-listing` for Apache-style directory pages), and `NewRegistry` walks the catalog so an entry with a backend needs **no Go constructor** — Gradle and Maven are already served this way and their concrete fetchers are deleted. `concreteFetchers` in `registry.go` is the honest inventory of what is still Go — today only Rust, and only for its layout healer (`MergeComponents`/`CheckLayout`): its constructor wins the registry walk while FetchRemoteVersions/GetDownloadURL/FetchChecksum delegate to the data backend (`generic()`). Every other SDK is served by a backend kind: json-index (identity, Go's nested files, Flutter's records mode, .NET's channel-major records), html-listing, regex-listing, gcs-prefix-list, github-releases, adoptium (JDK's two-level majors+LTS -> assets) and android-repository (the XML feed). Go uses nested per-platform archive selection (`assetArrayField`/`assetMatch`); Flutter uses a records-mode `json-index` (per-GOOS feed override, `base_url`-relative URLs, per-version dedup preferring the host arch, pattern fallback); Dart uses the `gcs-prefix-list` kind (paginated prefix listing, version from a path segment). The `github-releases` kind serves Ruby (dual repo via a Windows override, YJIT-priority asset suffixes, constructed-URL fallback), Perl (GitHub on Unix, a Strawberry-Perl `json-index` override on Windows with a `.zip` portable filter and a `checksumField`), Python (asset-regex versioning, concurrent pages, cross-page dedup) and PHP on Unix; PHP on Windows is a `regex-listing` override whose vs-tag comes from the listing, with a one-time platform warning carried in the data. Node.js is served by `json-index` too: its six-platform archive map, LTS/date fields, `minMajor` and SHASUMS256 checksum URL all live in the data, and the generic fetcher implements `ChecksumFetcher` plus the PATH-copy classification (external nvm detection) the concrete Node fetcher had. `backend_test.go` pins both parsers against fixture feeds, all six platform template combos, the mirror path, the error paths, and a data-only SDK that registers and fetches with no Go fetcher existing.
- `internal/appcore` — the service bootstrap both shells share. A CLI command never constructs a service itself.
- `internal/shimmanager` rescan: `RescanSdk` reconciles bin dirs ↔ commands mapping ↔ shim files under the shims.json lock (post-install tools gain shims, stale entries lose them); wired into `RefreshStaleShims` (write-level startup), `doctor`'s shims-config check (reports `repaired`, folding in the startup heal via `LastRescanChanges`), same-version `switch`, and pkgmgr mutations. Global tool dirs (`globaldirs.go`) are plain PATH entries for active SDKs, never shims; their facts come from `internal/sdk/registry.json`, the rendering is shell syntax and stays here.
- `internal/gui` state watcher (`watch.go`): stats state.rev/config.json/shims.json/settings.json once a second, debounces 400ms, emits `svc:state-changed` (literal at the emit site for the events guard); the frontend refetches all open views on it and on window focus. `cli.Execute` bumps state.rev through the injectable `NotifyStateChange` seam after every settled invocation.
- `internal/gui` — the Wails binding facade (`App`). Thin delegates only; assembly stays in `appcore`. Exported methods are part of the frontend binding surface (`frontend/wailsjs/go/gui/App.*`). Window-chrome theming (`ApplyWindowTheme`, `theme_*.go`) talks to AppKit/GTK through `github.com/ebitengine/purego` — Wails v2's `WindowSet*Theme` are no-ops off Windows, and purego keeps the repo cgo-free (`CGO_ENABLED=0` CI). `system` mode must UNPIN the chrome so the webview's `prefers-color-scheme` keeps following the OS.
- Windows CLI entry: the app binary is GUI-subsystem (`-H windowsgui`), so cmd.exe neither waits for it nor shows its interactive output. `shimmanager.EnsureSetup` installs `~/.svc/shims/svc.exe` — a hardlink to the console-subsystem base shim — which forwards argv to the app binary (`shim.Run`'s svc-forward branch), relays stdio and exits with the child's code. Discovery key: `appPath` in settings.json, recorded by `SettingsManager.RecordAppPath` at `LevelWrite` and `svc init`. Desktop shortcuts keep pointing at the GUI-subsystem exe — a console exe must never be the desktop entry point (it would flash a console window).

### Contracts a new command must keep

- **stdout is results only.** Progress, notes, warnings and lock messages go to stderr (`Printer.Note`, `ProgressRenderer`). `svc list | grep` and `svc install --json | jq` both depend on it.
- **`--json` emits exactly one document on stdout.** A command with nothing to report still emits one, so a cron job can parse unconditionally.
- **Never open a window or a file dialog, and never relaunch the binary.** A path is an argument; a confirmation is `--yes`. `TestNoCliCommandReachesForAFileDialog` scans every `cmd_*.go` for dialog calls, and `runner.swapBinary` hard-codes `update.ApplyOptions{Relaunch: false}`. The one deliberate exception is the desktop entry point itself: `Dispatch` routes a macOS bundle launch / lone `--gui` to `runGUI` in `main.go` (on macOS a terminal `--gui` is handed to `open -a` so the window gets the registered name/icon). No cobra command may open a window.
- **The exit code comes from the error, not from the command.** Return an `apperr` and `exitcode.go` maps its code; that table is exhaustive and `exitcode_test.go` fails when `apperr` declares a code the table lacks. A mistyped command line must be a `UsageError` (exit 2) rather than a bare `fmt.Errorf` (exit 1), which is what the `noArgs` / `exactArgs` / `rangeArgs` / `anyArgs` wrappers are for.
- **Wording is borrowed from the GUI catalogs, not rewritten.** A command that ports a window reuses that window's keys; only text with no GUI counterpart goes into the `cli` group of *both* `zh.json` and `en.json`. `TestCliWordingIsSharedWithTheGUI` and `TestCliCatalogGroupHasNoDeadKeys` enforce the two halves.
- **A mutating operation takes the op lock after its confirmation, in BOTH shells**: the CLI through `runner.withOpLock`, the GUI through `App.withOpLock` (`internal/gui`), at the outermost point of one user-visible operation. Never take it inside a service: installer calls storage, and the lock is not re-entrant. `internal/gui/oplock_guard_test.go` enumerates the mutating bindings and fails when one loses its lock; `CancelInstall` must stay lock-free (it cancels an operation that HOLDS the lock).

### Adding a command

1. `internal/cli/cmd_<group>.go` plus `cmd_<group>_test.go` in the same package.
2. Register the constructor in `addCommands` (`internal/cli/commands.go`). The list is explicit on purpose, so the whole shipped surface is visible in one place and the collision guard enumerates exactly that tree.
3. The name must not collide with a binary any SDK installs (`npm`, `go`, `java`, ...) — `TestNoCommandNameCollidesWithAnSdkBinary` fails if it does. That is why the npm-scoped commands live under `svc pkg`.
4. Bootstrap through `readCore()` unless the command genuinely writes. `writeCore()` is the only path to `appcore.LevelWrite`, the level permitted to edit the shell rc or the Windows registry PATH.
5. Document it in the CLI chapter of **both** `README.md` and `README.ZH_CN.md`, as a table row or an example. `readme_test.go` walks the live command tree and fails until both do; it also pins the global-flag table, the exit-code table, the SDK count and the legacy invocations.

### Testing a command

Drive `cli.Execute` with buffers and inject the seams: `OpenHome` (a `config.Config` pointed at `t.TempDir()` via `SetHomeDir` / `SetSvcDir`), `Env` (so the resolved mode does not depend on whether the test binary happens to have a tty), and `Spawn` / `Swap` (so no background process outlives the suite). Never touch the real `~/.svc`, and never let a test run the real swap script: it waits for *this* process to exit and then renames the binary it ran from, which under `go test` is the test executable.

### Help text is localized (since the full-i18n change)

Help, usage labels, flag descriptions, completion descriptions and the parse/arity errors cobra and pflag produce all come from the catalogs, in the run's language. The catalog is resolved **before the tree is built** (`resolveEarlyCatalog`): `--lang` (scanned from raw argv by `scanLangFlag`) beats `SVC_LANG` beats settings.json (read through the injectable `ExecuteInput.SettingsLang` seam — help never opens the SVC home). Command `Short`/`Long` and flag descriptions are `r.T("cli.…", nil)` calls with **literal keys** — the catalog guards read the source AST and cannot see a dynamic key. The usage template (`tree_text.go`) mirrors cobra's default with catalog labels; the help and completion commands are taken over from cobra so their prose is translatable (the generated completion scripts themselves are machine data and stay cobra's). cobra/pflag error formats are mapped to `cli.err.*` keys by `usageErrorPatterns`; an unmapped shape falls through to the marker-aware rendering. Command names, flag names, `[flags]`/`[command]` placeholders and the scripts are machine surface and stay English. Tests that assert English prose pin `EnvLang: "en"` (or `--lang en`); the default language is `zh`, matching the app.

## TODO Tracking

When a fix or feature addresses an item documented in a tracking file (e.g. `note/todo.md`), the **same commit** (or PR) that fixes the code MUST also update the item's status in the tracking file (e.g. change `unfixed` to `fixed (#PR)`). This keeps tracking files in sync with the codebase — no stale unfixed items for already-fixed bugs.

Rules:
- If the tracking file is in `.gitignore` (like `note/`), update it locally but do NOT `git add` it — the status is for local reference only.
- If the tracking file IS tracked by git, `git add` it together with the code fix so both land in the same commit.
- Update status to include the PR number or commit hash for traceability (e.g. `fixed (#74)`).

## Why Recreate `dev` Each Cycle

**Always create a fresh `dev` branch from `main` for each development cycle. Never reuse an old `dev` or rebase `dev` onto `main`.**

`main`'s squash-merge commits have `committer = GitHub <noreply@github.com>`. The pre-push identity scan rejects any noreply-committer commit inside `dev`'s push range. If `dev` is rebased onto or merged with `main`, the noreply squash commits enter `dev`'s push range and pre-push fails.

Creating `dev` fresh from `main` each cycle keeps the push range = only the new commits (main's noreply squashes sit on `origin/main`, not counted as "new" and not scanned), so pre-push passes.

## Caveats

- `git push --delete <branch>` and force-pushes are rejected by the pre-push hook (it errors on `new=0000` ref deletions and on noreply in a force-push range). Use the GitHub API (`gh api -X DELETE repos/mose-x/svc/git/refs/heads/dev`) or `gh release delete --cleanup-tag` for tags.
- CI merge race: after CI completes, `mergeStateStatus` may show `BLOCKED` for ~10-30s before flipping to `CLEAN` (the push-event run has `commit-lint` skipped; the PR-event run passes). Poll `gh pr view <n> --json mergeStateStatus` until `CLEAN` before merging.

## Development Workflow (Mandatory)

Every code change MUST follow this exact sequence. No steps may be skipped.

### Step 1: Branch
```bash
git checkout main && git fetch origin && git merge --ff-only origin/main
git checkout -b dev   # only "dev" is allowed by pre-push hook
```

### Step 2: Code + Tests
- Write the fix/feature code.
- Write unit tests covering happy path + edge cases + error paths.
- Extract arch-dependent logic into pure functions taking `(goos, goarch string)` for cross-platform testability.
- If modifying shell scripts (`scripts/*.sh`), run `bash -n` for syntax + ensure LF line endings (`.gitattributes` forces `*.sh` to LF).

### Step 3: Local Verification (MUST pass before commit)
```bash
gofmt -w .                    # auto-format
go vet ./...                  # static analysis
go build ./...                # compile check
go test ./...                 # ALL tests must pass
```

For CRLF check on Go files (Windows autocrlf artifacts):
```bash
for f in <changed .go files>; do tr -d '\r' < "$f" > /tmp/x.lf && gofmt -l /tmp/x.lf; done
# (empty output = clean)
```

**If `go test ./...` fails, do NOT proceed. Fix the failing test first.**
**Do NOT use `--no-verify` to bypass hooks — fix the root cause.**

### Step 4: Commit
```bash
git add <specific files>   # never `git add -A` or `git add .`
git commit -m "fix(scope): description"
```

The pre-commit hook will run `go vet` on staged Go files. If the hook rejects, fix the issue and re-commit.

### Step 5: Push
```bash
# Delete old remote dev if it exists (from previous PRs):
# Use gh API (not git push --delete — the hook can't handle ref deletions):
HTTPS_PROXY=http://127.0.0.1:7890 gh api -X DELETE repos/mose-x/svc/git/refs/heads/dev 2>/dev/null || true

# Push with proxy (Clash on port 7890 — github.com is blocked without proxy):
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 git push -u origin dev
```

The pre-push hook will scan the push range + run the per-language `test` stage (`go test`).

### Step 6: PR + CI
```bash
GH="/c/Users/mose/AppData/Local/Microsoft/WinGet/Packages/GitHub.cli_Microsoft.Winget.Source_8wekyb3d8bbwe/bin/gh.exe"
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 "$GH" pr create --base main --head dev --title "..." --body "..."
```

CI runs on the PR (`.github/workflows/ci.yml`):
1. `gofmt -l .` + `go vet ./...` (Linux)
2. `go build ./...` + `go test ./...` (Ubuntu, Windows, macOS — 3 OSes)
3. `commit-lint` (PR only — checks conventional commits + identity)

**ALL checks must pass (green). Do NOT merge if any check fails or is pending.**

### Step 7: Merge
```bash
# Poll mergeStateStatus until CLEAN (avoids the push/PR event race):
for i in $(seq 1 10); do
  S=$(HTTPS_PROXY=http://127.0.0.1:7890 "$GH" pr view <PR_N> --json mergeStateStatus --jq .mergeStateStatus)
  echo "[$i] $S"
  case "$S" in CLEAN|BEHIND) break;; esac
  sleep 10
done
HTTPS_PROXY=http://127.0.0.1:7890 "$GH" pr merge <PR_N> --squash
```

### Step 8: Cleanup
```bash
# Delete remote dev (via API — git push --delete is rejected by the hook):
HTTPS_PROXY=http://127.0.0.1:7890 "$GH" api -X DELETE repos/mose-x/svc/git/refs/heads/dev
# Sync local main:
HTTPS_PROXY=http://127.0.0.1:7890 git fetch origin
git checkout main && git merge --ff-only origin/main
git branch -D dev
```

### Step 9: Tag (only if releasing a new version)
```bash
# Delete old tag if re-tagging (via gh release delete --cleanup-tag, server-side):
HTTPS_PROXY=http://127.0.0.1:7890 "$GH" release delete v<X.Y.Z> --cleanup-tag --yes
# Re-create tag at current main HEAD:
git tag -a v<X.Y.Z> -m "Release vX.Y.Z: ..."
HTTPS_PROXY=http://127.0.0.1:7890 git push origin v<X.Y.Z>
```

Tagging triggers `build.yml` -> builds 6 platform assets (Win x64/arm64, macOS x64/arm64, Linux x64/arm64) + `sha256sums.txt` + creates a GitHub Release.

## Local Environment Setup (Windows)

### Prerequisites
- **Go 1.25+** (via SVC or system)
- **Node.js 18+** (via SVC or system) — for Wails frontend build
- **Wails CLI**: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- **Clash proxy** on port 7890 (github.com is GFW-blocked; all git/gh commands need `HTTPS_PROXY=http://127.0.0.1:7890`)
- **gh CLI** installed via winget (`winget install GitHub.cli`) + `gh auth login` (interactive, browser flow)

### Proxy pattern
All git push/fetch and gh commands need the proxy:
```bash
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 git push origin dev
```
GitHub-hosted CI runners are NOT behind the GFW — they don't need the proxy. Only local commands do.

### Known issues
- **CRLF**: Windows autocrlf converts .go files to CRLF in the working tree. CI (Linux) checks out LF — `gofmt -l` may show false "needs fmt" locally. Use `tr -d '\r' < file | gofmt -l` to verify on LF-normalized content. `.gitattributes` forces `*.sh` to LF (CRLF breaks bash heredocs/case on Linux/macOS).
- **`python3` on Windows**: SVC's Python shim only provides `python` (Windows CPython has no `python3.exe`). The code-hooks `commit-msg` hook uses `python3 -c` for message-length counting. SVC now creates the `python3` alias itself (PR #69/#71); if the hook still fails, a Go-compiled `python3.exe` wrapper can be placed at `~/.svc/shims/python3.exe` (delegates to the `python` shim).
- **Merge race**: after CI completes, `mergeStateStatus` may show `BLOCKED` for 10-30s before flipping to `CLEAN`. Poll before merging (see Step 7).
- **`--no-verify`**: never use for normal commits/pushes. Only for ref deletions/force-pushes that the hook can't process. Prefer the GitHub API (`gh api -X DELETE`) for branch/tag deletion.
- **Dev branch stale commits**: if `dev` accumulates stale commits from prior PRs, the merge-base goes stale -> add/add conflicts. Always recreate `dev` fresh from `main` each cycle (Step 1).
