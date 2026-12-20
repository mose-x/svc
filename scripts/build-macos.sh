#!/usr/bin/env bash
# Build the macOS .app, DMG, and self-update .bin for svc.
#
# Usage:   ./scripts/build-macos.sh <version> [arch]
#   version:  release version, e.g. 1.1.0
#   arch:     amd64 | arm64  (default: native GOARCH)
#
# Produces in build/bin/:
#   svc-<ver>-macos-<x64|arm64>.dmg   (first-install)
#   svc-<ver>-macos-<x64|arm64>.bin   (in-app self-update)
#
# Prereqs: Go 1.25+, Node 18+, Wails CLI, jq, create-dmg (brew), Pillow (pip3).
# macOS-only: hdiutil/create-dmg/iconutil/sips are macOS tools.
#
# This script is the single source of truth for the macOS packaging steps;
# .github/workflows/build.yml calls it so CI and local builds produce
# byte-identical artifacts.
set -euo pipefail

VERSION="${1:?version required, e.g. 1.1.0}"
ARCH="${2:-$(go env GOARCH)}"
case "$ARCH" in
  amd64) ASSET_ARCH="x64" ;;
  arm64) ASSET_ARCH="arm64" ;;
  *) echo "unsupported arch: $ARCH (want amd64|arm64)" >&2; exit 1 ;;
esac

APP="build/bin/svc.app"

# --- Code signing mode
# Apple Silicon leaves no choice: the kernel refuses to exec an arm64 Mach-O
# carrying no LC_CODE_SIGNATURE at all -- launchd reports "Launchd job spawn
# failed" with POSIX error 163 and the app never even reaches Gatekeeper. Go's
# linker ad-hoc signs every darwin/arm64 binary it produces, so the signature is
# there to keep; stripping it makes the artifact unrunnable on the only
# architecture it was built for. The two architectures are therefore packaged
# differently on purpose:
#
#   amd64  strip both signatures. An unsigned quarantined .app still offers the
#          right-click -> Open bypass, while an ad-hoc signed one is reported as
#          "damaged" with no bypass at all.
#   arm64  sign ad-hoc after every bundle mutation, and do not stamp the DMG
#          with com.apple.quarantine -- ad-hoc *and* quarantined is precisely
#          the un-bypassable "damaged" case, so an arm64 install has to end up
#          unquarantined (the README and the cask caveats say how).
#
# Set SVC_CODESIGN_IDENTITY to a real identity ("Developer ID Application: ...")
# to sign both architectures properly. That is the only configuration a strict
# MDM policy accepts, and it is worth being blunt about why: amfid rejects
# ad-hoc with -423, and the kernel rejects unsigned arm64 outright, so on such a
# machine those are the only two outcomes and neither works. A Developer ID
# build additionally needs notarization, and cannot be self-updated by swapping
# a bare binary -- internal/update re-signs ad-hoc because no user's machine
# holds the private key.
SIGN_ID="${SVC_CODESIGN_IDENTITY:--}"
if [ "$ARCH" = "arm64" ] || [ -n "${SVC_CODESIGN_IDENTITY:-}" ]; then
  SIGN_BUNDLE=1
else
  SIGN_BUNDLE=0
fi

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

# --- Build .app
# SVC_SKIP_BINDINGS=1 (set by scripts/build-macos-local.sh) passes
# -skipbindings so Wails does not run the ad-hoc-signed binding-generator
# binary (amfid kills it under MDM). CI leaves it unset -> bindings are
# regenerated each build (catches drift). When skipping, frontend/wailsjs/
# must be current (commit refreshed bindings before changing Go App methods).
WAILS_FLAGS=""
[ "${SVC_SKIP_BINDINGS:-0}" = "1" ] && WAILS_FLAGS="-skipbindings"
wails build $WAILS_FLAGS -platform "darwin/$ARCH" -o svc
# wails writes the binary 0700; a bundle binary must be executable by
# every user on the machine, not just the one who installed it.
chmod 0755 "$APP/Contents/MacOS/svc"

# amd64 only: strip the ad-hoc signature Wails/Go applies to the .app, so a
# quarantined install still offers the right-click -> Open bypass instead of
# being reported as "damaged". Strip BOTH the bundle signature AND the inner
# executable's ad-hoc: removing only the bundle seal while leaving the inner
# binary ad-hoc-signed leaves a signature mismatch that Gatekeeper still
# rejects (confirmed on a strict MDM Mac: bundle-only strip still blocked;
# stripping both let the app launch).
#
# arm64 must never reach this block. The claim that used to justify it -- that
# the arm64 kernel re-applies an ad-hoc signature at exec time -- is false: the
# kernel refuses the exec, and the shipped arm64 .bin had no LC_CODE_SIGNATURE
# at all. See the signing-mode note above.
if [ "$SIGN_BUNDLE" = 0 ]; then
  codesign --remove-signature "$APP" 2>/dev/null || true
  codesign --remove-signature "$APP/Contents/MacOS/svc" 2>/dev/null || true
fi

# --- Apply rounded desktop icon (Dock/Launchpad readability).
ICONSET="$(mktemp -d)/icon.iconset"
mkdir -p "$ICONSET"
SRC="build/desktop-icons/icon-white-bg.png"
for sz in 16 32 64 128 256 512; do
  sips -z "$sz" "$sz" "$SRC" --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
  sips -z "$((sz*2))" "$((sz*2))" "$SRC" --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
done
sips -z 1024 1024 "$SRC" --out "$ICONSET/icon_512x512@2x.png" >/dev/null
ICNS="$(dirname "$ICONSET")/iconfile.icns"
iconutil -c icns "$ICONSET" -o "$ICNS"
cp "$ICNS" "$APP/Contents/Resources/iconfile.icns"

# Sign after every bundle mutation, not before: replacing the icon above
# invalidates the seal Wails/Go applied, and a bundle whose seal is broken is
# what Gatekeeper reports as "damaged". Inner executable first, then the bundle
# that seals it. There is no nested code to reach (no frameworks, no helpers),
# so --deep is not needed and is deliberately not used.
#
# Not fatal-free on purpose: under `set -e`, a failed signature aborts the
# build, which is correct -- an arm64 artifact that is not signed cannot run
# anywhere, so shipping it would only move the failure onto the user.
if [ "$SIGN_BUNDLE" = 1 ]; then
  codesign --force --sign "$SIGN_ID" "$APP/Contents/MacOS/svc"
  codesign --force --sign "$SIGN_ID" "$APP"
fi

# --- Create DMG with a pure-white background + English red security hint.
command -v create-dmg >/dev/null 2>&1 || brew install create-dmg

# Create a throwaway venv for Pillow (DMG background image generation).
VENV="$(mktemp -d)"
python3 -m venv "$VENV"
"$VENV/bin/pip" install --quiet Pillow

BG_PATH="build/bin/dmg_bg.png"
export BG_PATH VERSION ARCH
"$VENV/bin/python" << 'PYEOF'
import os
from PIL import Image, ImageDraw, ImageFont

w, h = 660, 400
img = Image.new("RGBA", (w, h), (255, 255, 255, 255))
draw = ImageDraw.Draw(img)

def load_font(size):
    for path in [
        "/System/Library/Fonts/Helvetica.ttc",
        "/System/Library/Fonts/Supplemental/Arial.ttf",
    ]:
        try:
            return ImageFont.truetype(path, size)
        except Exception:
            pass
    return ImageFont.load_default()

title_font = load_font(24)
hint_font = load_font(14)
small_font = load_font(12)
cx = w / 2

draw.text((cx, 40), "SVC", fill=(30, 30, 46, 255),
          font=title_font, anchor="mm")
draw.text((cx, 130),
          "Drag the app icon to the Applications folder on the right",
          fill=(90, 90, 90, 255), font=hint_font, anchor="mm")

# Security hint in RED. English per spec. It differs per architecture, because
# the two architectures ship differently and only one of them has a Finder
# bypass to point at.
#
# amd64 is unsigned, so the bypass is the Finder one: right-click -> Open.
# `xattr -cr` is deliberately NOT suggested there -- on an unsigned app,
# stripping quarantine routes the launch down the provenance path, which a
# strict MDM policy SIGKILLs.
#
# arm64 is ad-hoc signed (the kernel refuses to exec an arm64 Mach-O with no
# signature at all), and a *signed* quarantined app has no Finder bypass:
# Gatekeeper reports "damaged" and offers nothing to click. Clearing the one
# quarantine attribute off the installed app is the only thing that launches it,
# so that is what gets printed -- scoped to the attribute and to
# /Applications/svc.app rather than a blanket `xattr -cr`. On a strict-MDM Mac
# even that fails, because amfid rejects the ad-hoc signature itself, and only a
# Developer ID signed and notarized build helps.
#
# The third line is arm64 only, and it is the way out that needs no attribute
# cleared at all: quarantine is stamped by whatever downloaded the file, not by
# this DMG, so a curl download arrives clean and the dragged-out app opens on
# the first try. A user who would rather not run a command against
# /Applications gets told so here, where the alternative is still one download
# away. Intel has no equivalent line because it does not need one -- its
# unsigned app has the Finder bypass.
RED = (200, 0, 0, 255)
if os.environ.get("ARCH") == "arm64":
    lead = 'If macOS says "damaged" or refuses to open:'
    action = "Run:  xattr -dr com.apple.quarantine /Applications/svc.app"
    extra = "Or download this DMG with curl instead of a browser: no quarantine, no command."
else:
    lead = 'If macOS says "cannot be opened":'
    action = 'Right-click the app  ->  Open  ->  "Open"'
    extra = ""
draw.text((cx, 290), lead, fill=RED, font=small_font, anchor="mm")
draw.text((cx, 320), action, fill=RED, font=hint_font, anchor="mm")
if extra:
    draw.text((cx, 352), extra, fill=RED, font=small_font, anchor="mm")

img.save(os.environ["BG_PATH"])
PYEOF

DMG_NAME="svc-${VERSION}-macos-${ASSET_ARCH}.dmg"
create-dmg \
  --volname "SVC" \
  --background "$BG_PATH" \
  --window-pos 200 120 \
  --window-size 660 400 \
  --icon-size 100 \
  --app-drop-link 480 200 \
  --icon "svc.app" 180 200 \
  --no-internet-enable \
  "build/bin/${DMG_NAME}" \
  "$APP"

# amd64 only: stamp the DMG with com.apple.quarantine so a drag-installed .app
# inherits it and launches via Gatekeeper (right-click -> Open), not the
# provenance path that SIGKILLs unsigned binaries under MDM. Browser-downloaded
# DMGs get quarantine automatically; this covers locally-built / non-browser
# DMGs (the xattr is lost when CI uploads the artifact, but release downloaders
# get it from the browser anyway).
#
# arm64 skips it: the signature there is mandatory, and quarantine plus a
# signature is exactly the combination Gatekeeper reports as "damaged" with no
# bypass. A browser-downloaded arm64 DMG still arrives quarantined, which is why
# the arm64 install instructions clear the attribute after installing.
if [ "$SIGN_BUNDLE" = 0 ]; then
  xattr -w com.apple.quarantine "0083;00000000;SVC;|com.mose-x.sdkversioncontrol" \
    "build/bin/${DMG_NAME}" 2>/dev/null || true
fi

# --- Extract bare inner binary for in-app self-update.
# ApplyUpdate swaps the executable inside the existing .app bundle, not the
# bundle itself, so ship the inner binary as a separate .bin asset.
BIN_NAME="svc-${VERSION}-macos-${ASSET_ARCH}.bin"
cp "$APP/Contents/MacOS/svc" "build/bin/${BIN_NAME}"

echo
echo "Built:"
echo "  build/bin/${DMG_NAME}"
echo "  build/bin/${BIN_NAME}"
