# Contributing to SVC

[中文](CONTRIBUTING.ZH_CN.md)

Thank you for your interest in SVC. This file covers the development setup, the rules a change has to satisfy before it can merge, and the release process. User documentation lives in [README.md](README.md), the packaging scripts are documented in [scripts/README.md](scripts/README.md), and MDM-managed macOS installs in [docs/mdm-install.md](docs/mdm-install.md).

## Filing an Issue

- **Bugs**: the OS and architecture, the SVC version (`svc --version`), how it was installed (`.dmg` / `.deb` / `.rpm` / NSIS installer / Homebrew / self-update), what you ran, what happened instead, and the relevant lines from `~/.svc/logs/`. The output of `svc doctor` helps too.
- **Feature requests**: what you were trying to accomplish, not only the mechanism you have in mind.

## Development Setup

### Prerequisites

- Go 1.25+
- Node.js 18+
- Wails CLI v2: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- Linux only: `libgtk-3-dev libwebkit2gtk-4.0-dev libayatana-appindicator3-dev librsvg2-dev`
- `jq`, if you intend to run the packaging scripts
- At the repo root, `npm install` once: it installs the pinned prettier the git hooks format-check with. `package.json` pins it to an exact version, so `npx prettier` at the root can never drift to a newer formatter that disagrees with the committed files. The app's own dependencies live in `frontend/`.

### Run and Build

```bash
wails dev            # dev window with hot reload
wails build          # current platform
wails build -o svc   # custom output filename
```

Wails v2 cannot cross-compile Linux (CGO links webkit2gtk/gtk), so Linux ARM64 needs a native machine; Windows ARM64 and macOS ARM64 do cross-compile from amd64, because neither uses CGO. On Linux the window needs an X11 display — under a pure Wayland session, run it through XWayland (`GDK_BACKEND=x11`).

`scripts/build-windows.sh`, `scripts/build-macos.sh` and `scripts/build-linux.sh` are the very scripts CI publishes releases with, so a local run produces the same artifacts. Prerequisites and per-platform behavior are in [scripts/README.md](scripts/README.md).

### Where the Code Lives

- The **root package holds only** `main.go` (entry wiring) and `i18n_embed.go` + `i18n_embed_test.go` (the `go:embed` glue). An embed cannot reach outside its own directory tree, and `frontend/` and `about.json` sit at the repo root, so those three files physically cannot move. Every other Go file belongs under `internal/<pkg>`, next to the package it serves — `internal/packaging/repo_layout_test.go` fails a new root `.go` file by name.
- `internal/gui` is the Wails binding facade, `internal/cli` the command tree, `internal/sdk` the per-SDK fetch and install logic, `internal/shim` + `internal/shimmanager` the shim executor and its installation, `internal/update` the self-updater.
- `frontend/` is the React + TypeScript app. `frontend/src/i18n/en.json` and `zh.json` are the **single** catalog source: the CLI reads the same two files, so there is no second copy to keep in sync.
- `internal/sdk/registry.json` is the **single** source for what an SDK is: identifier, display name, identity colour, category, default endpoint and install layout (bin dirs, env vars, verify command, archive stripping) and global tool directories. The Go side embeds it (`internal/sdk/catalog.go`); `frontend/src/constants/sdk.ts` derives its maps from the same file. Adding an SDK starts there — [docs/adding-an-sdk.md](docs/adding-an-sdk.md) walks through it step by step — and `internal/sdk/catalog_test.go` fails if either shell keeps a second copy. An entry carrying a `backend` block (`json-index`, `html-listing`, `regex-listing`, `gcs-prefix-list`, `github-releases`, `adoptium` or `android-repository`) is fetched by the generic fetcher in `internal/sdk/backend.go` with no Go code at all; `registry.go`'s `concreteFetchers` map lists the SDKs whose parsing is still Go (today only Rust, for its layout healer).

## Rules a Change Has to Satisfy

### Tests Are Mandatory

Every new function, bug fix and behavior change ships with tests covering the happy path, edge cases and error paths, as `*_test.go` next to the code.

- Filesystem-touching tests use `t.TempDir()` and a fake SVC home (`config.Config{}.SetHomeDir(dir)`, then `cfg.SetSvcDir(dir)`). **Never touch the real `~/.svc/` in a test.**
- Tests are platform-aware wherever the code is (`.exe` vs bare name, hardlink vs `.cmd` wrapper), so they pass on all three CI operating systems.
- Architecture-dependent logic is extracted into pure functions taking `(goos, goarch string)`, which makes all six platform combos testable on any host.
- Shell script changes get at least a syntax check (`bash -n`) and keep LF line endings (`.gitattributes` forces it).
- The end-to-end suite (`go test -tags e2e ./e2e/...`) compiles the real binary and drives it against a throwaway HOME: real shims, real shell rc edits, real argv[0] dispatch, real cross-process lock. Unit tests inject those seams on purpose, so anything that only breaks across a process boundary belongs there. It runs on all three CI systems.
- A PR that changes code without changing tests will not be merged.

### Before You Push

```bash
gofmt -w .
go vet ./...
go build ./...
go test ./...
cd frontend && npm run lint && npm run build
go test -tags e2e ./e2e/...   # needs frontend/dist, so build the frontend first
```

### i18n Parity

Every user-visible string goes into **both** catalogs (`frontend/src/i18n/en.json` and `zh.json`), including CLI help, flag descriptions and error text — the CLI resolves its catalog before the command tree is built. Guard tests fail on drift, so a missing key shows up in CI rather than in someone's terminal.

### Documentation Parity

- A new or changed CLI command is documented in the CLI chapter of **both** `README.md` and `README.ZH_CN.md`. `internal/cli/readme_test.go` walks the live command tree and fails until both do; it also pins the global-flag table, the exit-code table, the SDK count and the legacy invocations.
- The two READMEs stay structurally parallel, and so do the two CONTRIBUTING files (`internal/packaging/contributing_test.go`).
- Maintainer release operations belong **here**, not in the READMEs: the READMEs are for people who use or build SVC, this file is for people who ship it.

### Commits

- Conventional Commits: `feat: …`, `fix(scope): …`, `docs: …`, `test: …`, `refactor: …`, `chore: …`
- ASCII subject of at most 100 characters, whole message at most 200 characters, no tool or attribution trailers.
- The Git hooks come from [mose-x/code-hooks](https://github.com/mose-x/code-hooks): `pre-commit` (identity + per-language fmt/lint), `commit-msg` (the message rules above) and `pre-push` (branch, identity and annotated-tag validation). The CI `commit-lint` job reuses that same repository, so it is the one layer `--no-verify` cannot bypass — do not use `--no-verify`, fix the cause.
- **One language per commit.** The hooks run each language's formatter over every staged file, so a commit mixing Go and Markdown is rejected; split it into a docs commit and a code commit.

### Pull Requests

Branch off `main` and open the PR against `main`. Every check has to be green — `fmt + vet`, `test (ubuntu-latest)`, `test (windows-latest)`, `test (macos-latest)` and `commit-lint`. PRs are squash-merged.

GitHub's macOS runners occasionally cancel a job that sat in the queue too long. That leaves a required check `cancelled`, which blocks the merge and cannot be overridden; pushing another commit (an empty one is enough) retriggers the workflow.

## Release Process (Maintainers)

CI is fully automated — the tag is the whole trigger:

```bash
git tag -a v1.2.3 -m "Release v1.2.3"
git push origin v1.2.3
```

[.github/workflows/build.yml](.github/workflows/build.yml) then builds all six targets (Windows x64/arm64, macOS x64/arm64, Linux x64/arm64), generates `sha256sums.txt` over every `svc-*` asset, and publishes a **non-draft** GitHub Release with generated notes — so `/releases/latest` resolves at once and the in-app updater sees the release immediately.

What is worth knowing before pushing one:

- **The version comes from the tag** (`refs/tags/v1.2.3` → `1.2.3`). A `workflow_dispatch` run has no tag, builds `0.0.0-dev` and publishes nothing: the release job only runs on a tag ref.
- **Pre-release tags**: a tag carrying `-rc`, `-beta`, `-alpha`, `-pre` or `-dev` is published as a GitHub pre-release, which keeps it out of `releases/latest`. The matching client-side guard is the digits-and-dots filter in `internal/update/update.go`, so an older build is never offered an rc either.
- **Linux ships two WebKit ABIs side by side**: `-22` links webkit2gtk-4.0 (built on `ubuntu-22.04`) and `-24` links webkit2gtk-4.1 (built on `ubuntu-24.04` with `-tags webkit2_41`; 24.04 dropped 4.0). The `.deb` and the `.rpm` both follow the split (`-22`/`-24` for the deb, `-40`/`-41` for the rpm, whose dependency is `webkit2gtk3` vs `webkit2gtk4.1`): Fedora 42+ ships only 4.1, so a single 4.0 rpm installed there and then could not start. The release step's asset glob is sorted on purpose — updaters older than the split take the _first_ bare Linux asset matching their architecture, so `-22` must sort before `-24`. Keep the suffixes numeric.
- **macOS signing is per architecture**: amd64 strips the ad-hoc signature (unsigned + quarantined still offers the right-click → Open bypass, while ad-hoc + quarantined reads as "damaged" with no bypass at all); arm64 keeps an ad-hoc signature, because the kernel refuses to exec an arm64 Mach-O carrying none. Set `SVC_CODESIGN_IDENTITY` to sign with a real identity — Developer ID plus notarization is the only combination a strict MDM policy accepts, see [docs/mdm-install.md](docs/mdm-install.md).
- **Asset names are a contract**: `svc-<ver>-<os>-<arch><ext>`, with `runtime.GOOS` `darwin` mapped to `macos` and `runtime.GOARCH` `amd64` mapped to `x64`. Which asset each platform updates itself from, and which ones are skipped on purpose, is tabled in the README's [Self-Update Mechanism](README.md#self-update-mechanism) chapter.
- **Homebrew**: the cask lives in [mose-x/homebrew-tap](https://github.com/mose-x/homebrew-tap), where a daily workflow rewrites the version and recomputes every `sha256` from the published release assets — a release needs no manual tap edit. Never check a cask copy into this repository: its hashes only exist once the assets are published, so a copy can only go stale, and `internal/cli/readme_test.go` fails if one comes back.
- **Fixing a bad tag**: delete the release and its tag server-side (`gh release delete v1.2.3 --cleanup-tag`), then tag the intended commit again. `git push --delete` and force-pushes are rejected by the `pre-push` hook, which is why this goes through the GitHub API.
- **Runs are serialized per ref and never cancelled in flight** — aborting a release build half-way is worse than letting it finish.
- **The committed version sources are dev sentinels, not release numbers**: `about.json` carries `0.0.0-dev`, `wails.json` `0.0.0`, `winres/winres.json` `0.0.0.0`. The packaging scripts stamp the tag's version into all three and restore them on exit, so a bare `go build` / `wails build` self-identifies as a dev build instead of reporting a stale release number (which used to trip the agent skill's "below 3.0.0 → stop" rule). `internal/packaging/version_source_test.go` fails if a real version is ever committed back.

### Windows Code Signing (SignPath)

Windows release assets are Authenticode-signed through [SignPath Foundation](https://signpath.org) when — and only when — the repository carries the two settings the pipeline gates on: the `SIGNPATH_ORGANIZATION_ID` variable and the `SIGNPATH_API_TOKEN` secret. Without them `build.yml` publishes unsigned Windows assets exactly as before, so a fork or a dry run never fails on a missing secret.

Setting it up once (maintainer):

1. Apply at [signpath.org/apply](https://signpath.org/apply); the repository's README `Code signing policy` section is what their terms check for.
2. In the SignPath organisation create the project, paste [.signpath/artifact-configuration.xml](.signpath/artifact-configuration.xml) as its artifact configuration, and create the `release-signing` policy (manual approval) plus a `test-signing` policy for dry runs.
3. Create an API token, store it as the `SIGNPATH_API_TOKEN` secret and the organisation id as the `SIGNPATH_ORGANIZATION_ID` variable. `SIGNPATH_PROJECT_SLUG` / `SIGNPATH_SIGNING_POLICY` override the defaults (`svc` / `release-signing`) if the project is ever named differently.

Per release: the Windows job packs `app/` and `installer/` into `signpath-unsigned.zip`, submits one signing request per architecture and waits up to an hour; a maintainer approves it in the SignPath UI, the signed binaries replace the unsigned ones in `build/bin`, and the release job publishes (and checksums) the signed assets. The job verifies each signed exe with `Get-AuthenticodeSignature` and fails on anything but `Valid`, so a silently unsigned release cannot ship.

## License

By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
