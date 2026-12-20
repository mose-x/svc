#!/usr/bin/env bash
#
# run-first-installed-local-mac-mdm.sh
# MDM 纳管 Mac 的首次启动修复脚本(标准版:run-first-installed-local-mac.sh)
# First-launch fix script for MDM-managed Macs (standard: run-first-installed-local-mac.sh)
#
# 与标准版的区别 / Differences from the standard script
# ==========================================================
#
# 1. 对 /Applications/svc.app 的所有操作走 sudo:MDM 部署的应用通常归
#    root 所有,登录用户无权修改。
#    All operations on /Applications/svc.app run under sudo: MDM-deployed
#    apps are usually root-owned and the logged-in user cannot modify them.
#
# 2. 额外安装系统级 CLI 链接 /usr/local/bin/svc(root):纳管机器的 PATH
#    可能不含 ~/.local/bin。应用启动时仍会自愈 ~/.local/bin/svc,两者指向
#    同一个二进制,不冲突。
#    Also installs the system-wide CLI link /usr/local/bin/svc (root):
#    managed machines may not have ~/.local/bin on PATH. The app still
#    self-heals ~/.local/bin/svc on launch; both point at the same binary.
#
# 3. 严格 MDM 的 arm64(amfid 以 -423 拒绝 ad-hoc)任何脚本都救不了:
#    只能 Developer ID 签名 + 公证,或 IT 加白名单。见 docs/mdm-install.md。
#    Strict-MDM arm64 (amfid rejects ad-hoc with -423) cannot be fixed by
#    any script: it needs a Developer ID signed + notarized build, or an
#    IT allowlist entry. See docs/mdm-install.md.
#
# 用法 / Usage:
#   chmod +x run-first-installed-local-mac-mdm.sh
#   ./run-first-installed-local-mac-mdm.sh
#
# 前提 / Prerequisites:
#   - svc 已安装到 /Applications(MDM 推送或手动拖入)
#     svc is installed in /Applications (MDM push or manual drag)
#   - 当前用户可 sudo(没有 sudo 的严格纳管机器请直接看 docs/mdm-install.md)
#     the current user can sudo (for strict machines without sudo, read
#     docs/mdm-install.md instead)
#

set -euo pipefail

APP="/Applications/svc.app"

if [ ! -d "$APP" ]; then
    echo "错误: $APP 不存在。请先安装 svc 到 /Applications。"
    echo "Error: $APP not found. Install svc into /Applications first."
    exit 1
fi

ARCH="$(uname -m)"

if [ "$ARCH" = "arm64" ]; then
    echo "1/4 清除所有 xattr / Clearing all xattrs..."
    sudo xattr -cr "$APP"

    echo "2/4 ad-hoc 重签内层二进制 / Re-signing inner binary ad-hoc..."
    sudo codesign --force --sign - "$APP/Contents/MacOS/svc"

    echo "3/4 ad-hoc 重签 bundle / Re-signing bundle ad-hoc..."
    sudo codesign --force --sign - "$APP"
else
    echo "1/4 去掉 bundle 签名 / Stripping bundle signature..."
    sudo codesign --remove-signature "$APP" 2>/dev/null || true

    echo "2/4 去掉内层二进制签名 / Stripping inner binary signature..."
    sudo codesign --remove-signature "$APP/Contents/MacOS/svc" 2>/dev/null || true

    echo "3/4 清除所有 xattr / Clearing all xattrs..."
    sudo xattr -cr "$APP"

    echo "4/4 重新打 quarantine / Re-stamping quarantine..."
    sudo xattr -w com.apple.quarantine "0083;00000000;SVC;|com.mose-x.sdkversioncontrol" "$APP"
fi

echo "安装系统级 CLI 链接 / Installing system-wide CLI link..."
sudo mkdir -p /usr/local/bin
sudo ln -sf "$APP/Contents/MacOS/svc" /usr/local/bin/svc

echo ""
echo "完成!正在启动应用... / Done! Launching app..."
open "$APP"
