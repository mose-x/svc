---
name: svc
description: Install, switch, inspect and remove SDK versions (Node.js, Go, JDK, Python, Rust and eleven more) with the svc CLI. Use when a task needs a specific SDK version present or active on this machine, or needs svc's own settings, download endpoints or logs. Not for project dependency managers such as npm, pip or go mod, and not for the svc GUI.
---

# svc

One binary, two shells: bare `svc` launches the desktop application, `svc <command>` runs headless and exits. Both share one store (`~/.svc`, `%USERPROFILE%\.svc` on Windows), so a version installed from a terminal shows up in the window, and the version the window activated is what `svc current` reports.

## Check the build first

```bash
svc version
```

The command tree only exists from **v3.0.0**. An older build knows just `init`, `setup`, `version` and `help`; for anything else it **opens a window and blocks forever**. If `svc version` prints a released version below 3.0.0, stop and tell the user to update rather than running a command that will hang the session. The one exception is the repository's dev sentinel: a source build (bare `go build`, `wails build`, a CI test binary) reports `svc 0.0.0-dev`, because the committed `about.json` carries that sentinel and only the packaging scripts stamp a real version from the git tag. `0.0.0-dev` is current main with the full command tree — proceed with it; only a _released_ number below 3.0.0 means an old install.

On macOS the check itself can come back empty. A quarantined unsigned binary is SIGKILLed by Gatekeeper before it prints a byte, so `svc version` exits **137** with nothing on either stream — and Homebrew stamps `com.apple.quarantine` on every cask it installs, with no flag left to opt out, so a brew-installed `svc` starts out in exactly that state.

What fixes it depends on the architecture, because the two ship differently. On Intel (`uname -m` prints `x86_64`) the app is unsigned and the user has to approve it once from Finder: right-click `svc` in `/Applications`, choose Open, then Open again. Nothing an agent can run substitutes for that click — report it and stop, do not retry, and do not read the silence as a broken build. The approval is recorded in the bundle's quarantine xattr (the user-approved bit), and `svc self update` only swaps the binary inside the bundle, so the bit survives the in-app update chain — once per machine there, not once per release. A fresh `brew install`, a reinstall or any re-download stamps a new quarantine attribute without the bit, so the one-time approval (Intel) or quarantine clear (arm64) above applies again in that case.

On Apple Silicon (`arm64`) the app is ad-hoc signed instead — the kernel refuses to exec an arm64 binary with no signature at all — and Finder offers no approval for a signed quarantined app, it just says "damaged". There the fix _is_ a command: `xattr -dr com.apple.quarantine /Applications/svc.app`. Ask the user before running it, since it drops Gatekeeper's assessment of that one app. arm64 assets from **v3.0.0 through v3.0.3** were shipped unsigned and cannot exec at all (launchd reports POSIX error 163), and their self-update payload is equally unsigned, so reinstall from a newer release instead of updating in place. A Mac under strict MDM management rejects ad-hoc signatures outright: on such a machine nothing here works and only a Developer ID signed build will.

## Hard rules

- **Bare `svc` prints help and exits 0.** The GUI starts from its desktop entry, never from a terminal command; builds older than v3.2 launched the GUI on bare `svc` and never returned, so always pass a command.
- **Pass `--yes` to every mutating command.** There is no interactive fallback: a command that would prompt refuses on a pipe (exit 2), and no command ever opens a dialog. A path is always an argument.
- **stdout is results and nothing else.** Progress, warnings, lock notices and hints go to stderr, so `svc current nodejs`, `svc dir nodejs` and `svc list --json` are safe to capture.
- **Parse with `--json`, never by splitting text.** It emits exactly one JSON document on stdout; progress becomes one JSON object per line on stderr.
- **Node.js may be refused.** When nvm, nvm-rust or nvm-windows owns the machine, `svc install nodejs`, `svc reinstall nodejs` and `svc switch nodejs` exit **2** with a "managed by nvm" message. That is deliberate — two managers writing the same `node` shim is a fight the user cannot see. Use nvm for Node.js instead; `svc uninstall nodejs` still works.
- **Never expect a restart.** `svc self update` hands the running binary to a swap script and exits 0; the new version is there the next time `svc` runs.
- **Leave `--install-path` alone** unless the user asks to operate on another SVC home. It applies to that run only and is never saved.
- **A switch does not reach an already-open shell.** The shims change, but a shell that cached its PATH keeps resolving the old binary. Tell the user to reopen the terminal, and do not judge the switch by what the current shell still finds.

## Exit codes

Stable by contract, so key on the number rather than on a localized sentence.

| Code | Meaning                                                                                                                            |
| ---- | ---------------------------------------------------------------------------------------------------------------------------------- |
| 0    | Success                                                                                                                            |
| 1    | Unclassified failure                                                                                                               |
| 2    | Usage error — missing argument, unknown command or flag, an operation the SDK layout forbids (including the Node.js refusal above) |
| 3    | Not found — unknown SDK, missing path, missing version directory, no backup to roll back to                                        |
| 4    | Integrity — checksum mismatch, incomplete SDK tree, version mismatch                                                               |
| 5    | Cancelled — SIGINT, or a declined confirmation prompt                                                                              |
| 6    | Network — HTTP status, proxy policy, disallowed scheme                                                                             |
| 7    | Busy — another `svc` process holds the operation lock and `--no-wait` was given                                                    |

## Everyday commands

```bash
svc list                                   # every SDK and its local state
svc status nodejs                          # one SDK in full
svc current nodejs                         # the active version, bare
svc dir nodejs                             # the install directory
svc versions nodejs --lts --limit 10       # what can be installed
svc install nodejs 22.11.0 --yes           # download, verify, activate
svc switch nodejs 20.18.0 --yes            # point the shims at an installed version
svc use nodejs 20.18.0 --yes               # pin it in this project's .svc.toml
svc uninstall nodejs 20.18.0 --yes         # delete one version's directory
svc import nodejs ./node-v22.11.0.tar.xz --yes   # adopt a local archive or directory
svc doctor                                 # self-check, repair what it can
svc list --json                            # the same table as one JSON document
```

`<sdk>` is the identifier `svc list` prints in its first column — `nodejs`, `go`, `jdk`, `python`, `rust`, `ruby`, `dotnet`, `php`, `perl`, `maven`, `gradle`, `flutter`, `android`, `dart`. Matching is case-insensitive and the display name works too.

Installing also activates: `svc install` is not a download-only command, and there is no flag to make it one.

## Where to look next

- Every command with its one-line purpose: [references/commands.md](references/commands.md)
- Arguments, flags and behaviour of one command: `svc <command> --help`
- Concurrency: mutating commands take a cross-process lock and wait by default; `--no-wait` turns waiting into exit 7.
