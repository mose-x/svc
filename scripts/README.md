# Scripts / 打包脚本

> Bilingual documentation (English / 中文) for local packaging and building.
> 双语文档(English / 中文),指导本地打包构建。

---

## Overview / 概览

These scripts build and package svc for each platform. They are shared between CI (`build.yml`) and local builds — the same script produces identical artifacts in both environments.

这些脚本为各平台构建和打包 svc。CI(`build.yml`)和本地构建共用同一套脚本——同一脚本在两边产出逐字节一致的产物。

| Script / 脚本 | Platform / 平台 | Output / 产物 |
|---|---|---|
| `build-windows.sh` | Windows (amd64/arm64) | bare `.exe` + NSIS installer `.exe` |
| `build-macos.sh` | macOS (amd64/arm64) | `.dmg` + `.bin` (self-update) |
| `build-macos-local.sh` | macOS (local MDM build) | same as above, with `-skipbindings` |
| `build-linux.sh` | Linux (amd64/arm64) | bare binary + `.deb` + `.rpm` |
| `run-first-installed-local-mac.sh` | macOS (post-install fix) | arch-aware signing / quarantine fix |

---

## Prerequisites / 前置条件

### All platforms / 所有平台

- **Go 1.25+** — `go version`
- **Node.js 18+** — `node --version`
- **Wails CLI** — `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- **jq** — for version bumping in `about.json`

### Windows

- **NSIS** — for the installer (`makensis`). Download from https://nsis.sourceforge.io. Add to PATH.
- **go-winres** — `go install github.com/tc-hib/go-winres@latest` (for Windows icon/manifest resources)

### macOS

- **create-dmg** — `brew install create-dmg` (the script auto-installs if missing)
- **Pillow** — `pip3 install Pillow` (for DMG background image; the script auto-installs if missing)
- **Xcode Command Line Tools** — for `codesign`, `xattr`, `sips`, `iconutil`

### Linux

- **GTK + WebKit2GTK** — `sudo apt-get install libgtk-3-dev libwebkit2gtk-4.0-dev libayatana-appindicator3-dev librsvg2-dev`
- **fpm** — `sudo gem install fpm` (for .deb/.rpm packaging; the script auto-installs if missing)
- **Pillow** — `sudo apt-get install python3-pil` (for icon resizing)

---

## Usage / 用法

### Windows / Windows 打包

```bash
# From Git Bash on Windows (or CI windows-latest):
./scripts/build-windows.sh <version> [arch]
# Example:
./scripts/build-windows.sh 1.1.0 amd64
```

**Produces / 产出:**
- `build/bin/svc-<version>-windows-x64.exe` — bare binary (for self-update)
- `build/bin/svc-<version>-windows-x64-installer.exe` — NSIS installer (for first-time install)

**Notes / 注意:**
- `arch` defaults to `$(go env GOARCH)` (usually `amd64`).
- Cross-compile arm64 on an amd64 machine: `./scripts/build-windows.sh 1.1.0 arm64` (CGO-free, no extra toolchain needed).
- The script builds the `svc-shim` console binary, generates Windows resources (icon/manifest via `go-winres`), builds the app + NSIS installer, and normalizes asset names.
- 脚本会构建 `svc-shim` 控制台二进制、生成 Windows 资源(图标/清单)、构建应用 + NSIS 安装器,并标准化产物名。

### macOS / macOS 打包

```bash
# Standard build (regenerates Wails bindings — for CI or non-MDM Macs):
./scripts/build-macos.sh <version> [arch]
# Example:
./scripts/build-macos.sh 1.1.0 arm64

# Local MDM Mac build (skips binding generation — see below):
./scripts/build-macos-local.sh <version> [arch]
```

**Produces / 产出:**
- `build/bin/svc-<version>-macos-<arch>.dmg` — DMG installer
- `build/bin/svc-<version>-macos-<arch>.bin` — bare inner binary (for self-update)

**Notes / 注意:**
- `arch` defaults to `$(go env GOARCH)`.
- Signing is per-architecture. amd64 strips the ad-hoc signature from both the `.app` bundle and the inner binary (`codesign --remove-signature`), because an unsigned quarantined app keeps the right-click → Open bypass while a signed one reads as "damaged"; arm64 keeps an ad-hoc signature (the kernel refuses to exec an unsigned arm64 Mach-O), re-signs after the icon replacement, and its DMG is left unquarantined.
- 签名按架构分叉。amd64 扒掉 `.app` bundle 和内层二进制的 ad-hoc 签名(未签名 + 带隔离还能走「右键 → 打开」旁路,签了名反而被判「已损坏」);arm64 保留 ad-hoc 签名(内核拒绝 exec 无签名的 arm64 Mach-O),换完图标后重签,且 DMG 不打隔离属性。
- Set `SVC_CODESIGN_IDENTITY` to a real identity (e.g. `Developer ID Application: ...`) to sign both architectures properly. That plus notarization is the only configuration a strict MDM policy accepts.
- 设置 `SVC_CODESIGN_IDENTITY` 为真实身份(如 `Developer ID Application: ...`)即可两种架构都正常签名;再加上公证,这是严格 MDM 策略唯一接受的配置。
- The DMG background image shows "Right-click -> Open" in red (English) as the launch instruction.
- DMG 背景图以红色英文显示 "Right-click -> Open" 作为启动指引。

#### `build-macos-local.sh` vs `build-macos.sh` / 两个 macOS 脚本的区别

| | `build-macos.sh` (CI) | `build-macos-local.sh` (local MDM) |
|---|---|---|
| Wails bindings | Regenerated each build (catches drift) | Skipped (`-skipbindings`) |
| Why / 原因 | CI runner has no MDM, binding-gen runs fine | MDM Mac: binding-gen runs an ad-hoc binary -> amfid kills it |

**Caveat / 注意:** `build-macos-local.sh` relies on the committed `frontend/wailsjs/` bindings being current. If you change Go `App` methods exposed to the frontend, run a non-skip `wails build` (on a non-MDM machine or CI) to regenerate + commit the bindings first.
**注意:** `build-macos-local.sh` 依赖仓库中已提交的 `frontend/wailsjs/` bindings 是最新的。如果改了暴露给前端的 Go `App` 方法,先在非 MDM 环境(或 CI)跑一次不带 `-skipbindings` 的 `wails build` 重新生成 + 提交 bindings。

### Linux / Linux 打包

```bash
./scripts/build-linux.sh <version> [arch]
# Example:
./scripts/build-linux.sh 1.1.0 amd64
```

**Produces / 产出:**
- `build/bin/svc-<version>-linux-x64` — bare binary (for self-update)
- `build/bin/svc-<version>-linux-x64.deb` — Debian package
- `build/bin/svc-<version>-linux-x64-40.rpm` / `-41.rpm` — RPM packages, one per WebKit ABI

**Notes / 注意:**
- `arch` defaults to `$(go env GOARCH)`.
- Linux ARM64 cannot be cross-compiled (Wails links webkit2gtk via CGO). Run on a native arm64 machine.
- Linux ARM64 无法交叉编译(Wails 通过 CGO 链接 webkit2gtk)。需在原生 arm64 机器上运行。
- The script auto-installs system dependencies (idempotent) + `fpm` if missing.
- 脚本会自动安装系统依赖(幂等)+ `fpm`(如果没装)。

---

## macOS first-launch fix / macOS 首次启动修复

### When to use / 什么时候用

After installing on macOS the app may be blocked ("damaged", SIGKILL 137, or on Apple Silicon a launch failure with POSIX error 163). The two architectures fail for opposite reasons, so the fix is arch-aware:

在 macOS 上安装后,应用可能被拦(「已损坏」、SIGKILL 137,或 Apple Silicon 上 POSIX 163 的启动失败)。两种架构失败的原因正好相反,所以修复也是按架构分叉的:

| | Intel (amd64) | Apple Silicon (arm64) |
|---|---|---|
| Signature shipped / 出厂签名 | none, stripped on purpose / 故意剥掉 | ad-hoc, kernel requirement / 内核要求 |
| Quarantine / 隔离属性 | stamped on the DMG on purpose / 故意打上 | must be absent / 必须没有 |
| Fix / 修复 | right-click → Open in Finder / 访达里右键 → 打开 | `xattr -dr com.apple.quarantine /Applications/svc.app` |
| Strict MDM / 严格 MDM | works via the bypass / 旁路可用 | no fix; needs Developer ID + notarization / 无解,需 Developer ID + 公证 |

`run-first-installed-local-mac.sh` applies the right combination for whichever architecture it runs on: on Intel it strips both signatures and re-stamps a clean quarantine so the app takes Gatekeeper's right-click → Open bypass; on arm64 it clears every xattr and re-signs the inner binary and the bundle ad-hoc.

`run-first-installed-local-mac.sh` 会按自己运行的架构选对组合:Intel 上扒掉两层签名、重新打一个干净的 quarantine,让应用走 Gatekeeper 的「右键 → 打开」旁路;arm64 上清除所有 xattr,并把内层二进制和 bundle 重签成 ad-hoc。

### Usage / 用法

```bash
# After dragging the .app to /Applications from the DMG:
chmod +x scripts/run-first-installed-local-mac.sh
./scripts/run-first-installed-local-mac.sh
```

- On Intel, run once on first install; after that double-click the `.app` directly. On arm64, re-run it after any reinstall or upgrade that re-quarantines the app (a browser download, or a brew install).
- Intel 上只需首次安装运行一次,之后直接双击 `.app`;arm64 上每次重装或升级导致重新隔离(浏览器下载、brew 安装)之后都要再跑一次。
- If installing from a CI release DMG downloaded via browser, Intel usually needs nothing (the browser adds the quarantine the bypass relies on), while arm64 still needs the quarantine cleared.
- 从 CI release 浏览器下载 DMG 安装时,Intel 通常不需要此脚本(浏览器会加上旁路所依赖的 quarantine),arm64 仍然需要清隔离属性。

---

## CI vs Local / CI 与本地构建的区别

| | CI (`build.yml`) | Local (these scripts) |
|---|---|---|
| Runner | GitHub-hosted (Win/macOS/Linux) | Your machine |
| Proxy | Not needed (runners are outside GFW) | Required on Windows behind GFW (`HTTPS_PROXY=http://127.0.0.1:7890`) |
| Script | Same (`scripts/build-*.sh`) | Same |
| Output | Identical artifacts | Identical artifacts |

CI 和本地构建用**同一套脚本**,产物逐字节一致。唯一区别:CI runner 不需要代理(在 GFW 外),本地 Windows 需要 Clash 代理。

---

## Troubleshooting / 常见问题

### `wails: command not found`
Install the Wails CLI: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
安装 Wails CLI。

### `makensis not found` (Windows)
Install NSIS from https://nsis.sourceforge.io and add to PATH.
安装 NSIS 并加到 PATH。

### `create-dmg: command not found` (macOS)
The script auto-installs it via `brew install create-dmg`. If that fails, run it manually.
脚本会通过 `brew install create-dmg` 自动安装。如果失败,手动执行。

### Python-related hook failures (Windows)
The code-hooks `commit-msg` hook uses `python3 -c`. SVC's Python shim only provides `python` (Windows CPython has no `python3.exe`). SVC now creates the `python3` alias itself (PR #69/#71). If the hook still fails, compile a `python3.exe` wrapper (see `note/` or AGENTS.md known issues).
code-hooks 的 `commit-msg` 钩子用 `python3 -c`。SVC 的 Python shim 只有 `python`(Windows CPython 没有 `python3.exe`)。SVC 现在自己创建 `python3` alias(PR #69/#71)。如果钩子还失败,编译一个 `python3.exe` wrapper(见 `note/` 或 AGENTS.md)。

### `cargo build` fails after installing Rust (sysroot issue)
Rust's sysroot (`lib/rustlib`) is in a sibling directory (`rust-std-{target}/`), not under `cargo/` or `rustc/`. SVC's `MergeComponents` merges it automatically, per `{target}/lib` — the `rustc` component ships its own `lib/rustlib/` (holding `etc/` and `{target}/bin/`), which must not be mistaken for an already-merged std. The layout is re-checked at every startup and after every version switch, so an install left broken by an older build repairs itself.
Rust 的 sysroot(`lib/rustlib`)在兄弟目录(`rust-std-{target}/`),不在 `cargo/` 或 `rustc/` 下。SVC 的 `MergeComponents` 会自动合并,粒度是 `{target}/lib`——`rustc` 组件自带 `lib/rustlib/`(里面是 `etc/` 和 `{target}/bin/`),不能当成 std 已合并。每次启动和每次切换版本后都会重新检查布局,旧版本装坏的会自己修好。

### `rustfmt` / `clippy-driver` fail to start (missing `librustc_driver`)
The Rust tarball keeps one directory per component, so the tools outside `rustc/` cannot resolve rustc's shared runtime. SVC bridges it during install (`LinkComponentRuntime`: symlinks into `<component>/lib` on Unix, hardlinks of `rustc/bin/*.dll` on Windows), and re-checks the layout at every startup and after every version switch — versions installed before the fix are repaired instead of needing a reinstall.
Rust 压缩包按组件分目录,`rustc/` 之外的工具找不到 rustc 的共享运行时。SVC 在安装时就会桥接(`LinkComponentRuntime`:Unix 软链到 `<component>/lib`,Windows 把 `rustc/bin/*.dll` 硬链过去),并在每次启动和每次切换版本后重新检查布局——修复前安装的版本会自动修好,无需重装。

### A command has no shim after an upgrade (e.g. `rust-analyzer`)
`shims.json` records the bin dirs as they were at install/switch time, so a component added to an SDK in a later release never reaches PATH. SVC compares the recorded bin dirs and env vars against the fetcher at every startup and re-runs the shim configuration for anything stale, so the new commands appear after a restart — no version switch needed.
`shims.json` 里记的是安装/切换当时的 bin 目录,所以后续版本给某个 SDK 新增的组件不会自动进 PATH。SVC 每次启动都会把记录的 binDirs/envVars 和 fetcher 当前的对比,过时就重新生成 shim,重启后新命令即可用,不需要切版本。

### macOS app "damaged" after install
See the [macOS first-launch fix](#macos-first-launch-fix--macos-首次启动修复) section above.
见上面的 [macOS 首次启动修复](#macos-first-launch-fix--macos-首次启动修复) 章节。

### Git push fails (connection reset)
You're behind the GFW without a proxy. Set `HTTPS_PROXY=http://127.0.0.1:7890` for all git/gh commands.
你在 GFW 后没开代理。所有 git/gh 命令加 `HTTPS_PROXY=http://127.0.0.1:7890`。
