#!/usr/bin/env bash
# Build the Linux bare binary, .deb, and .rpm for svc.
#
# Usage:   ./scripts/build-linux.sh <version> [arch] [webkit]
#   version:  release version, e.g. 1.1.0
#   arch:     amd64 | arm64  (default: native GOARCH)
#   webkit:   4.0 | 4.1      (default: 4.0)
#
# Produces in build/bin/ (suffix 22 = webkit 4.0 / Ubuntu 22.04 jammy,
# 24 = webkit 4.1 / Ubuntu 24.04 noble, which dropped 4.0):
#   svc-<ver>-linux-<x64|arm64>-<22|24>      (bare binary, self-update)
#   svc-<ver>-linux-<x64|arm64>-<22|24>.deb  (first-install)
#   svc-<ver>-linux-<x64|arm64>-<40|41>.rpm   (one per WebKit ABI, like the deb)
#
# Prereqs: Go 1.25+, Node 18+, Wails CLI, jq, fpm (ruby gem),
#   libgtk-3-dev libwebkit2gtk-<4.0|4.1>-dev libayatana-appindicator3-dev
#   librsvg2-dev, python3-pil. Wails v2.12 links webkit2gtk-4.0 by default and
#   4.1 with -tags webkit2_41. Linux ARM64 cannot be cross-compiled (webkit2gtk
#   CGO), so run this script on a native arm64 host for arm64.
#
# This script is the single source of truth for the Linux packaging steps;
# .github/workflows/build.yml calls it so CI and local builds produce identical
# artifacts.
set -euo pipefail

VERSION="${1:?version required, e.g. 1.1.0}"
# Package-metadata version: apt/dnf sort "2.0.2-rc2" ABOVE the final "2.0.2",
# which would strand rc users (no upgrade path to the stable release). The
# tilde sorts below everything (incl. the empty revision), so "2.0.2~rc2"
# upgrades cleanly to "2.0.2" in both dpkg and rpmvercmp (rpm >= 4.10).
# Stable tags contain no hyphen and pass through unchanged. Asset file names
# and about.json/wails.json keep the full version; only the deb/rpm metadata
# uses PKG_VER.
PKG_VER="$(printf '%s' "$VERSION" | sed 's/-/~/')"
ARCH="${2:-$(go env GOARCH)}"
case "$ARCH" in
  amd64) ASSET_ARCH="x64" ;;
  arm64) ASSET_ARCH="arm64" ;;
  *) echo "unsupported arch: $ARCH (want amd64|arm64)" >&2; exit 1 ;;
esac
DEB_ARCH="$ARCH"
if [ "$ARCH" = "amd64" ]; then
  RPM_ARCH="x86_64"
else
  RPM_ARCH="aarch64"
fi
# WebKit ABI variant. Wails v2.12 selects the pkg-config module via the
# webkit2_41 build tag; the asset suffix tells the updater (and the user)
# which ABI a binary is linked against. 4.0 -> 22 (jammy), 4.1 -> 24 (noble).
WEBKIT="${3:-4.0}"
case "$WEBKIT" in
  4.0) ABI_SUFFIX="22"; WAILS_TAGS="";           DEB_WEBKIT_DEP="libwebkit2gtk-4.0-37" ;;
  4.1) ABI_SUFFIX="24"; WAILS_TAGS="-tags webkit2_41"; DEB_WEBKIT_DEP="libwebkit2gtk-4.1-0" ;;
  *) echo "unsupported webkit: $WEBKIT (want 4.0|4.1)" >&2; exit 1 ;;
esac

# The rpm carries the same ABI suffix the deb does: Fedora 42+ ships only
# webkit2gtk4.1, so a single 4.0 rpm installs but cannot start there (the
# binary links libwebkit2gtk-4.0.so.37, which is absent) -- which is how the
# dock ended up with no SVC icon on a "successfully installed" package.
RPM_ABI_SUFFIX="4${WEBKIT#4.}"
RPM_WEBKIT_DEP="webkit2gtk3"
if [ "$WEBKIT" = "4.1" ]; then
  RPM_WEBKIT_DEP="webkit2gtk4.1"
fi


# --- System dependencies (idempotent; safe to re-run). Requires sudo.
if ! pkg-config --exists "webkit2gtk-$WEBKIT" 2>/dev/null; then
  echo "Installing system dependencies (requires sudo)..."
  sudo apt-get update
  sudo apt-get install -y \
    libgtk-3-dev "libwebkit2gtk-$WEBKIT-dev" \
    libayatana-appindicator3-dev librsvg2-dev \
    ruby ruby-dev python3-pil
fi
command -v fpm >/dev/null 2>&1 || sudo gem install fpm

# --- Bump about.json so the binary reports the correct version to CheckUpdate.
jq --arg v "$VERSION" '.version = $v' about.json > about.json.tmp && mv about.json.tmp about.json
jq --arg v "$VERSION" '.info.productVersion = $v' wails.json > wails.json.tmp && mv wails.json.tmp wails.json
echo "Version bumped to $VERSION in about.json, wails.json"

# R9: Restore exactly the files this script bumped (about.json, wails.json only
# -- winres/winres.json is Windows-specific and never touched here, so
# restoring it would silently discard unrelated uncommitted changes).
# Guard with [ -n "$VERSION" ] so the checkout only runs when the script got
# past the version-bump step (early exit before VERSION is set would otherwise
# try to restore files that were never modified).
trap '[ -n "$VERSION" ] && git checkout about.json wails.json 2>/dev/null' EXIT

# --- Build the bare binary.
# -o sets the exact output name (wails does NOT append an arch suffix when
# -o is given), so build/bin/svc is ready to rename as-is.
# WAILS_TAGS is intentionally unquoted: it is either empty or "-tags webkit2_41".
wails build -platform "linux/$ARCH" -o svc $WAILS_TAGS
ASSET_NAME="svc-${VERSION}-linux-${ASSET_ARCH}-${ABI_SUFFIX}"
mv "build/bin/svc" "build/bin/${ASSET_NAME}"
# wails writes the binary 0700; fpm preserves source modes, so without this
# the deb/rpm install /usr/bin/svc root-only and no ordinary user can run the
# CLI (or the GUI from a desktop entry).
chmod 0755 "build/bin/${ASSET_NAME}"

# --- Build .deb and .rpm with a .desktop entry + hicolor icons so the app
# shows up in application launchers with a proper icon.
DEB_NAME="svc-${VERSION}-linux-${ASSET_ARCH}-${ABI_SUFFIX}.deb"
RPM_NAME="svc-${VERSION}-linux-${ASSET_ARCH}-${RPM_ABI_SUFFIX}.rpm"
STAGING="$(mktemp -d)"
mkdir -p "$STAGING/share/applications"
cat > "$STAGING/share/applications/sdkversioncontrol.desktop" <<'DESKTOP'
[Desktop Entry]
Type=Application
Name=SVC
Comment=Manage SDK versions in one place
Exec=/usr/bin/svc --gui
Icon=sdkversioncontrol
Terminal=false
Categories=Development;
StartupWMClass=SVC
DESKTOP
SRC_ICON="build/desktop-icons/icon-white-bg.png"
for sz in 16 32 48 64 128 256 512; do
  d="$STAGING/share/icons/hicolor/${sz}x${sz}/apps"
  mkdir -p "$d"
  # Pass the icon path, size, and destination as argv (never interpolate shell
  # vars into the Python source): the program is single-quoted so the shell
  # leaves it literal, matching the safe pattern in scripts/build-macos.sh.
  # The LANCZOS getattr chain keeps the resampling filter working across Pillow
  # versions (Resampling enum since 9.1, module constant before, int 1 fallback).
  python3 -c 'import sys; from PIL import Image; src, size, dest = sys.argv[1], int(sys.argv[2]), sys.argv[3]; res = getattr(getattr(Image, "Resampling", Image), "LANCZOS", 1); Image.open(src).resize((size, size), res).save(dest)' \
    "$SRC_ICON" "$sz" "$d/sdkversioncontrol.png"
done

fpm -s dir -t deb \
  -n svc -v "${PKG_VER}" -a "${DEB_ARCH}" \
  --depends libgtk-3-0 \
  --depends "$DEB_WEBKIT_DEP" \
  --depends libayatana-appindicator3-1 \
  --depends librsvg2-2 \
  --description "SVC" \
  --url "https://github.com/mose-x/svc" \
  --maintainer "mose-x <602187256@qq.com>" \
  -p "build/bin/${DEB_NAME}" \
  "build/bin/${ASSET_NAME}=/usr/bin/svc" \
  "$STAGING/share/=/usr/share/"

# RPM: one per WebKit ABI, mirroring the deb. RHEL9 and Fedora <=41 take -40
# (webkit2gtk3), Fedora 42+ takes -41 (webkit2gtk4.1).
fpm -s dir -t rpm \
  -n svc -v "${PKG_VER}" -a "${RPM_ARCH}" \
  --depends gtk3 \
  --depends "$RPM_WEBKIT_DEP" \
  --depends libayatana-appindicator3 \
  --depends librsvg2 \
  --description "SVC" \
  --url "https://github.com/mose-x/svc" \
  --maintainer "mose-x <602187256@qq.com>" \
  -p "build/bin/${RPM_NAME}" \
  "build/bin/${ASSET_NAME}=/usr/bin/svc" \
  "$STAGING/share/=/usr/share/"

echo
echo "Built:"
echo "  build/bin/${ASSET_NAME}"
echo "  build/bin/${DEB_NAME}"
echo "  build/bin/${RPM_NAME}"
