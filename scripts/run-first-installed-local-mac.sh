#!/usr/bin/env bash
#
# run-first-installed-local-mac.sh
# 本地构建的 macOS DMG 首次启动修复脚本
# First-launch fix script for locally-built macOS DMG installs
#
# 什么时候用这个脚本 / When to use this script
# ==========================================================
#
# 当你从本地构建的 DMG 安装了 svc 后,macOS 可能会因为
# 签名和隔离属性的问题阻止应用启动(表现为"已损坏,无法打开"或进程
# 被 SIGKILL 137 杀掉)。这在严格 MDM 管控的 Mac 上尤为常见。
#
# After installing svc from a locally-built DMG, macOS may
# block the app from launching due to ad-hoc signature + quarantine
# attributes. You'll see "damaged and can't be opened" or the process
# gets SIGKILL'd (exit 137). This is especially common on strict MDM
# managed Macs.
#
# 这个脚本按架构走两条不同的路 / This script branches on architecture.
#
# Intel (x86_64) 四步 / four steps:
#   1. 去掉 .app bundle 的 ad-hoc 签名 / Strip ad-hoc signature from .app bundle
#   2. 去掉内层二进制的 ad-hoc 签名 / Strip ad-hoc signature from inner binary
#   3. 清除所有 xattr(含浏览器下载的 quarantine)/ Clear all xattrs
#   4. 重新打一个干净的 quarantine(走 Gatekeeper 旁路)/ Re-stamp fresh quarantine
#
# Apple Silicon (arm64) 三步 / three steps:
#   1. 清除所有 xattr / Clear all xattrs
#   2. ad-hoc 重签内层二进制与 bundle / Re-sign inner binary and bundle ad-hoc
#   3. 启动 / Launch
#
# arm64 上绝不能剥签名:内核拒绝 exec 没有 LC_CODE_SIGNATURE 的 arm64 Mach-O
# (launchd 报 "Launchd job spawn failed",POSIX 163),应用根本起不来。而
# ad-hoc 签名 + 带 quarantine 又会被 Gatekeeper 判成「已损坏」且没有旁路,
# 所以 arm64 唯一可行的组合是「ad-hoc 签名 + 不带 quarantine」。
#
# Never strip the signature on arm64: the kernel refuses to exec an arm64
# Mach-O with no LC_CODE_SIGNATURE (launchd reports "Launchd job spawn failed",
# POSIX 163), so the app cannot start at all. And ad-hoc *plus* quarantine is
# what Gatekeeper reports as "damaged" with no bypass, so the only workable
# arm64 combination is "ad-hoc signed, not quarantined".
#
# 严格 MDM 纳管的机器上 arm64 仍然无解:amfid 以 -423 拒绝 ad-hoc,而未签名
# 的 arm64 二进制又被内核拒绝。那种机器只能用 Developer ID 签名 + 公证的
# 构建,或让 IT 加白名单。
# On a strict-MDM machine arm64 still has no answer: amfid rejects ad-hoc with
# -423 and the kernel rejects unsigned arm64 outright. Such a machine needs a
# Developer ID signed and notarized build, or an allowlist entry from IT.
#
# MDM 纳管机器 / MDM-managed machines:
#   用 run-first-installed-local-mac-mdm.sh(sudo 变体 + 系统级 CLI 链接)。
#   Use run-first-installed-local-mac-mdm.sh (sudo variant + system-wide CLI link).
#   详见 docs/mdm-install.md。/ See docs/mdm-install.md.
#
# CLI 链接不需要本脚本创建:应用启动时自愈 ~/.local/bin/svc(无需 root)。
# The CLI link needs no script: the app self-heals ~/.local/bin/svc on launch
# (no root required).
#
# 用法 / Usage:
#   chmod +x run-first-installed-local-mac.sh
#   ./run-first-installed-local-mac.sh
#
# 前提 / Prerequisites:
#   - svc 已从 DMG 拖到 /Applications
#     svc has been dragged to /Applications from the DMG
#   - 在 macOS 上运行(Run on macOS)
#
# 注意 / Note:
#   - Intel 上只需首次运行一次,之后直接双击 .app 即可。arm64 上每次重装或
#     升级导致重新隔离(浏览器下载、brew 安装)之后都要再跑一次。
#     On Intel, run once on first install; after that double-click the .app.
#     On arm64, re-run it after any reinstall or upgrade that re-quarantines the
#     app (a browser download, or a brew install).
#   - 如果从 CI release 浏览器下载的 DMG 安装,通常不需要此脚本
#     (浏览器会自动加正确的 quarantine)。
#     If installing from a CI release DMG downloaded via browser, this script
#     is usually not needed (the browser adds correct quarantine automatically).
#   - 此脚本需要 codesign 和 xattr 命令(macOS 自带)。
#     Requires codesign and xattr commands (bundled with macOS).
#

set -euo pipefail

APP="/Applications/svc.app"

if [ ! -d "$APP" ]; then
    echo "错误: $APP 不存在。请先从 DMG 拖到 /Applications。"
    echo "Error: $APP not found. Please drag the app to /Applications from the DMG first."
    exit 1
fi

ARCH="$(uname -m)"

if [ "$ARCH" = "arm64" ]; then
    echo "1/3 清除所有 xattr / Clearing all xattrs..."
    xattr -cr "$APP"

    echo "2/3 ad-hoc 重签内层二进制 / Re-signing inner binary ad-hoc..."
    codesign --force --sign - "$APP/Contents/MacOS/svc"

    echo "3/3 ad-hoc 重签 bundle / Re-signing bundle ad-hoc..."
    codesign --force --sign - "$APP"
else
    echo "1/4 去掉 bundle 签名 / Stripping bundle signature..."
    codesign --remove-signature "$APP" 2>/dev/null || true

    echo "2/4 去掉内层二进制签名 / Stripping inner binary signature..."
    codesign --remove-signature "$APP/Contents/MacOS/svc" 2>/dev/null || true

    echo "3/4 清除所有 xattr / Clearing all xattrs..."
    xattr -cr "$APP"

    echo "4/4 重新打 quarantine / Re-stamping quarantine..."
    xattr -w com.apple.quarantine "0083;00000000;SVC;|com.mose-x.sdkversioncontrol" "$APP"
fi

echo ""
echo "完成!正在启动应用... / Done! Launching app..."
open "$APP"
