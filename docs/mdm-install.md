# MDM 纳管 Mac 安装指南 / Installing SVC on MDM-managed Macs

本文说明 MDM(Mobile Device Management)纳管对 SVC 安装的影响,以及每种组合下可行的路径。
This document explains how MDM management affects SVC installs, and what works in each combination.

## 背景 / Background

SVC 的发布构建没有 Developer ID 签名:
SVC's release builds carry no Developer ID signature:

- **Intel (x86_64)**:不签名。带 quarantine 的未签名应用可以走 Finder「右键 → 打开」旁路。
  Unsigned. A quarantined unsigned app still offers the Finder right-click → Open bypass.
- **Apple Silicon (arm64)**:ad-hoc 签名。内核拒绝 exec 无签名的 arm64 Mach-O(launchd 报 POSIX 163),
  而 ad-hoc + quarantine 又被 Gatekeeper 判成「已损坏」且无旁路,所以发布组合是「ad-hoc + 无 quarantine」。
  Ad-hoc signed. The kernel refuses unsigned arm64 Mach-O (launchd POSIX 163), and ad-hoc + quarantine
  reads as "damaged" with no bypass, so releases ship "ad-hoc, not quarantined".

MDM 可以收紧以上任何一环:禁止 Gatekeeper 旁路、amfid 拒绝 ad-hoc(错误 -423)、限制 sudo、
锁定 /Applications 写权限。
MDM can tighten any of these: block the Gatekeeper bypass, make amfid reject ad-hoc (error -423),
restrict sudo, lock down /Applications writes.

## 决策矩阵 / Decision matrix

| 机器 / Machine | Intel | Apple Silicon |
|---|---|---|
| 未纳管 / Unmanaged | 右键 → 打开一次 / right-click → Open once | `xattr -dr com.apple.quarantine /Applications/svc.app`(浏览器下载时)/ (browser downloads) |
| 纳管但可 sudo / Managed, sudo available | `scripts/run-first-installed-local-mac-mdm.sh` | 同左(脚本重签 ad-hoc)/ same script (re-signs ad-hoc) |
| 严格纳管 / Strict MDM | IT 白名单或 Developer ID 构建 / IT allowlist or Developer ID build | **只有** Developer ID 签名 + 公证,或 IT 白名单 / **only** Developer ID + notarization, or IT allowlist |

严格纳管的 arm64 上,amfid 以 -423 拒绝 ad-hoc,内核又拒绝未签名二进制——任何本地脚本都无解,
不要反复重试。
On strict-MDM arm64, amfid rejects ad-hoc with -423 and the kernel rejects unsigned binaries — no local
script can fix this; do not keep retrying.

## CLI 的位置 / Where the CLI lives

| 链接 / Link | 谁创建 / Created by | 需要 root / Needs root |
|---|---|---|
| `~/.local/bin/svc` | 应用每次启动自愈(标准路径)/ the app on every launch (standard) | 否 / No |
| `/usr/local/bin/svc` | MDM 脚本 / the MDM script | 是 / Yes |
| Homebrew 前缀(Intel `/usr/local/bin`,ARM `/opt/homebrew/bin`)/ Homebrew prefix | cask 的 `binary`  stanza / the cask's `binary` stanza | 否(Homebrew 拥有前缀)/ No (Homebrew owns the prefix) |

标准安装不需要 root:应用启动时把 `~/.local/bin/svc` 指向自身,并通过 `~/.svc.rc` 把
`~/.local/bin` 加进 PATH。MDM 脚本额外装 `/usr/local/bin/svc`,用于 PATH 不含 `~/.local/bin`
的纳管机器;两个链接指向同一个二进制。
The standard install needs no root: on launch the app points `~/.local/bin/svc` at itself and adds
`~/.local/bin` to PATH via `~/.svc.rc`. The MDM script additionally installs `/usr/local/bin/svc` for
managed machines whose PATH lacks `~/.local/bin`; both links target the same binary.

## 给 IT 的白名单信息 / Allowlist information for IT

- Bundle ID:`com.wails.svc`
- 安装路径 / Install path:`/Applications/svc.app`
- CLI 链接 / CLI links:`~/.local/bin/svc`、`/usr/local/bin/svc`(MDM 脚本)/ (MDM script)
- 数据目录 / Data dir:`~/.svc`(可自定义)/ (customizable)
- 严格策略需要 / Strict policies require:Developer ID 签名 + Apple 公证的构建,
  或将上述路径与 bundle ID 加入允许列表。
  a Developer ID signed + Apple-notarized build, or allowlisting the paths and bundle ID above.

## 开发者在 MDM Mac 上本地打包 / Local packaging on an MDM Mac

`wails build` 会运行一个 ad-hoc 签名的绑定生成器,严格 MDM 的 amfid 会在 provenance 路径上杀掉它。
用本地包装脚本跳过绑定生成:
`wails build` runs an ad-hoc-signed binding generator that strict-MDM amfid kills on the provenance
path. Use the local wrapper to skip binding generation:

```bash
./scripts/build-macos-local.sh <version> [arch]
```

它设置 `SVC_SKIP_BINDINGS=1`,依赖仓库里已提交的 `frontend/wailsjs/` 绑定。改动了暴露给前端的
Go 方法后,先在非纳管机器或 CI 上跑一次完整 `wails build` 重新生成并提交绑定。
It sets `SVC_SKIP_BINDINGS=1` and relies on the committed `frontend/wailsjs/` bindings. After changing
Go methods exposed to the frontend, regenerate + commit the bindings with a full `wails build` on a
non-managed machine or CI first.

安装本地 DMG 后:普通机器跑 `scripts/run-first-installed-local-mac.sh`,纳管机器跑
`scripts/run-first-installed-local-mac-mdm.sh`。
After installing a local DMG: run `scripts/run-first-installed-local-mac.sh` on a normal machine,
`scripts/run-first-installed-local-mac-mdm.sh` on a managed one.
