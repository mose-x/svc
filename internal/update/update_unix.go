//go:build !windows

package update

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"svc/internal/apperr"
)

func getUpdateFilePath() string {
	return filepath.Join(os.TempDir(), "svc_update_new")
}

// backupPath returns <exe>.bak, used by ApplyUpdate to keep the previous
// binary so RollbackUpdate can restore it on failure.
func backupPath(currentExe string) string {
	return currentExe + ".bak"
}

// shellQuote wraps a string in single quotes for safe shell interpolation.
// Single quotes inside the string are escaped via the standard '\” idiom.
// Unlike double quotes, single-quoted strings have no interpolation, so
// paths containing $, `, ", spaces, etc. are safe.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// writeTempScript writes content to a freshly created temp script with an
// UNPREDICTABLE name and returns the path. os.CreateTemp opens with
// O_CREATE|O_EXCL (never follows a pre-planted symlink, refuses to overwrite
// an existing file) and picks a random suffix, closing the two hazards of the
// old fixed /tmp names (svc_updater.sh / svc_rollback.sh):
//
//  1. symlink attack — a local attacker pre-creates the fixed path as a
//     symlink to an arbitrary file; a plain os.WriteFile then follows it and
//     overwrites the target with the script body;
//  2. TOCTOU swap — the attacker replaces the script between write and exec,
//     injecting commands that run with the user's privileges.
//
// The file is created 0600 and chmod'd to 0700 so /bin/sh can execute it.
func writeTempScript(pattern, content string) (string, error) {
	f, err := os.CreateTemp(os.TempDir(), pattern)
	if err != nil {
		return "", fmt.Errorf("failed to create temp script: %w", err)
	}
	scriptPath := f.Name()
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(scriptPath)
		return "", fmt.Errorf("failed to write temp script: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(scriptPath)
		return "", fmt.Errorf("failed to write temp script: %w", err)
	}
	if err := os.Chmod(scriptPath, 0700); err != nil {
		os.Remove(scriptPath)
		return "", fmt.Errorf("failed to make temp script executable: %w", err)
	}
	return scriptPath, nil
}

// secureUpdatePayload moves the downloaded payload from the fixed, guessable
// download path to an unpredictable temp name (CreateTemp: O_CREATE|O_EXCL,
// random suffix) and returns the new path. The fixed /tmp/svc_update_new name
// could be pre-planted or swapped by a local attacker between the download
// and the updater script's mv; referencing the unpredictable name in the
// script removes that window. The rename happens inside the same temp dir,
// so it is atomic (same filesystem).
func secureUpdatePayload(fixedPath string) (string, error) {
	f, err := os.CreateTemp(os.TempDir(), "svc_update_payload_*")
	if err != nil {
		return "", fmt.Errorf("failed to reserve temp payload name: %w", err)
	}
	securePath := f.Name()
	f.Close()
	if err := os.Rename(fixedPath, securePath); err != nil {
		os.Remove(securePath)
		return "", fmt.Errorf("failed to secure update payload: %w", err)
	}
	return securePath, nil
}

// bundleDisplayName is the name macOS shows for the app in the menu bar, the
// Dock, Launchpad and Spotlight. It has to agree with wails.json's
// info.productName, which is what both Info.plist templates are rendered from;
// nothing at build time derives one from the other, so displayname_test.go in
// internal/gui pins the two together.
const bundleDisplayName = "SVC"

// buildBundleInfoSync renders the sh snippet that keeps a macOS .app bundle's
// Info.plist in step with the binary that was just put in place. exeQ is the
// already shell-quoted path of that binary.
//
// A self-update only replaces Contents/MacOS/svc, so without this the bundle
// keeps reporting the version its .dmg was built with -- Finder "Get Info",
// LaunchServices and anything else reading CFBundleShortVersionString -- even
// though `svc version` and the in-app About page are already correct. The
// display name goes stale the same way: a bundle installed before the app was
// renamed carries CFBundleName=svc and no CFBundleDisplayName at all, and no
// amount of binary swapping fixes either, so the menu bar keeps showing the
// old name after an otherwise successful update.
//
// The version is read back from the binary itself instead of being threaded
// through from version.json: both scripts already exec that binary to relaunch
// it, and deriving the version from the bytes that actually landed keeps the
// rollback path from ever disagreeing with what it restored. The value is
// re-checked against a strict charset before it reaches PlistBuddy, so hostile
// or truncated `version` output cannot inject shell. The name needs no such
// check -- it is a compile-time constant, quoted once by shellQuote -- but it
// is stamped inside the same guard, so an unusable version still leaves the
// plist wholly untouched rather than half-renamed.
//
// Both name keys go through Set-then-Add because CFBundleDisplayName only
// entered the plist templates with the rename: a bundle built before that has
// to grow the key rather than have it set.
//
// Outside an .app bundle -- every Linux layout -- there is no Info.plist next
// to the binary's parent directory and the whole snippet is a no-op.
func buildBundleInfoSync(exeQ string) string {
	return fmt.Sprintf(`plist="$(dirname %[1]s)/../Info.plist"
if [ -f "$plist" ] && [ -x /usr/libexec/PlistBuddy ]; then
    new_ver=$(%[1]s version 2>/dev/null | awk '{print $2; exit}')
    case "$new_ver" in
    '' | *[!A-Za-z0-9._+-]*) new_ver="" ;;
    esac
    if [ -n "$new_ver" ]; then
        new_name=%[2]s
        echo "Syncing bundle info to $new_name $new_ver..."
        for key in CFBundleName CFBundleDisplayName; do
            /usr/libexec/PlistBuddy -c "Set :$key $new_name" "$plist" 2>/dev/null ||
                /usr/libexec/PlistBuddy -c "Add :$key string $new_name" "$plist" 2>/dev/null || true
        done
        for key in CFBundleShortVersionString CFBundleVersion; do
            /usr/libexec/PlistBuddy -c "Set :$key $new_ver" "$plist" 2>/dev/null ||
                /usr/libexec/PlistBuddy -c "Add :$key string $new_ver" "$plist" 2>/dev/null || true
        done
    fi
    # LaunchServices caches the bundle name at registration time, so a plist
    # stamp alone leaves Launchpad and Spotlight showing the old name until
    # the database refreshes on its own (which can take a logout). Force it.
    lsreg="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
    if [ -x "$lsreg" ]; then
        "$lsreg" -f "$(dirname "$plist")/.." 2>/dev/null || true
    fi
fi`, exeQ, shellQuote(bundleDisplayName))
}

// buildBundleResign renders the sh snippet that restores a macOS .app bundle's
// code signature after the swap, or nothing at all where a signature is neither
// required nor wanted.
//
// On arm64 it is mandatory, for two separate reasons. The kernel refuses to exec
// an arm64 Mach-O carrying no LC_CODE_SIGNATURE -- launchd reports "Launchd job
// spawn failed" with POSIX error 163 -- so the binary that just landed has to be
// signed. And both steps before this one invalidate whatever signature the
// bundle had: replacing Contents/MacOS/svc breaks the seal over it, and
// PlistBuddy rewriting Info.plist breaks the seal over that, which is exactly
// what Gatekeeper reports as "damaged". So sign the binary first and the bundle
// that seals it second.
//
// The identity is ad-hoc and cannot be anything else: re-applying a Developer ID
// signature needs the private key, which no user's machine has. A Developer ID
// build therefore cannot be self-updated by swapping a bare binary at all -- it
// would have to ship a signed bundle or package.
//
// goarch is the running binary's own runtime.GOARCH, not `uname -m`: an amd64
// build under Rosetta on Apple Silicon reports arm64 from uname while being an
// x86_64 executable that runs perfectly well unsigned, and signing it ad-hoc
// would only cost it the Intel bypass described below.
//
// On every other architecture this returns "". The amd64 build deliberately
// ships unsigned, because an unsigned quarantined .app still offers the
// right-click -> Open bypass while an ad-hoc signed one is reported as
// "damaged" with no bypass at all. Stamping a signature here would break every
// Intel install, so the guard is the whole point of the function.
func buildBundleResign(exeQ, goarch string) string {
	if goarch != "arm64" {
		return ""
	}
	return fmt.Sprintf(`if command -v codesign >/dev/null 2>&1; then
    bundle="$(dirname "$(dirname "$(dirname %[1]s)")")"
    if [ -f "$bundle/Contents/Info.plist" ]; then
        echo "Re-signing bundle (ad-hoc)..."
        codesign --force --sign - %[1]s 2>/dev/null || true
        codesign --force --sign - "$bundle" 2>/dev/null || true
    fi
fi
`, exeQ)
}

// buildRelaunchBlock renders the two script lines that start the binary the
// swap just put in place -- or nothing at all when relaunch is false.
//
// The GUI passes true: the window Quit closed has to come back, or "update
// installed" ends with the application simply gone. The CLI passes false,
// because `svc` with no arguments launches the GUI, so a script that restarted
// the binary would open a window at the end of a terminal command. That is the
// one thing the CLI contract forbids outright, and it is also why the CLI's
// script goes out through detach: a relaunching script that inherited stdout
// would print its own echo lines after the command's result had been written.
//
// exeQ is the already shell-quoted path of the binary. The script self-deletes
// either way; only the launch is conditional.
func buildRelaunchBlock(relaunch bool, message, exeQ string) string {
	if !relaunch {
		return ""
	}
	return fmt.Sprintf("echo \"%s\"\nnohup %s > /dev/null 2>&1 &\n", message, exeQ)
}

// buildUnixUpdateScript renders the /bin/sh body for ApplyUpdate. Extracted so
// the wait/backup/replace/verify/rollback logic can be unit-tested without
// launching the updater for real (it touches the running binary + quits the
// app). All paths are shell-quoted by the caller's Sprintf arguments. goarch is
// a parameter rather than a runtime.GOARCH read for the same reason: it lets the
// arm64 re-sign block be tested on an amd64 host.
func buildUnixUpdateScript(pid int, currentExe, bak, newExe, expectedHash string, relaunch bool, goarch string) string {
	exeQ := shellQuote(currentExe)
	bakQ := shellQuote(bak)
	newQ := shellQuote(newExe)
	hashQ := shellQuote(expectedHash)
	plistSync := buildBundleInfoSync(exeQ)
	resign := buildBundleResign(exeQ, goarch)
	launch := buildRelaunchBlock(relaunch, "Starting new version...", exeQ)
	return fmt.Sprintf(`#!/bin/sh
expected_hash=%s
echo "Waiting for application to close..."
timeout=60
while kill -0 %d 2>/dev/null; do
    sleep 1
    timeout=$((timeout - 1))
    if [ "$timeout" -le 0 ]; then
        echo "Update timed out waiting for app to exit, aborting"
        exit 1
    fi
done
echo "Cleaning stale backups..."
bak_dir=$(dirname %s)
for oldbak in "$bak_dir"/*.bak; do
    [ -e "$oldbak" ] || continue
    [ "$oldbak" = %s ] && continue
    rm -f "$oldbak"
done
echo "Backing up current binary..."
if ! mv -f %s %s 2>/dev/null; then
    # Cross-device: fall back to cp+rm. mv is atomic on same FS only.
    cp -f %s %s && rm -f %s
    if [ $? -ne 0 ]; then
        echo "Backup failed, aborting update"
        exit 1
    fi
fi
echo "Replacing application..."
if ! mv -f %s %s 2>/dev/null; then
    cp -f %s %s && rm -f %s
    if [ $? -ne 0 ]; then
        echo "Update failed! Restoring backup..."
        mv -f %s %s 2>/dev/null || cp -f %s %s
        exit 1
    fi
fi
chmod +x %s
echo "Verifying integrity..."
hash_output=$(sha256sum %s 2>/dev/null || shasum -a 256 %s)
actual_hash=$(echo "$hash_output" | cut -d' ' -f1)
if [ "$actual_hash" != "$expected_hash" ]; then
    echo "Checksum mismatch! Restoring backup..."
    mv -f %s %s 2>/dev/null || cp -f %s %s
    exit 1
fi
%s
%s
%srm -f "$0"
`, hashQ, pid, bakQ, bakQ, exeQ, bakQ, exeQ, bakQ, exeQ, newQ, exeQ, newQ, exeQ, newQ, bakQ, exeQ, bakQ, exeQ, exeQ, exeQ, exeQ, bakQ, exeQ, bakQ, exeQ, plistSync, resign, launch)
}

// buildUnixRollbackScript renders the /bin/sh body for RollbackUpdate.
// Extracted for the same testability reasons as buildUnixUpdateScript. A
// rollback needs the re-sign just as much as an update does: the .bak it
// restores is an unsigned-or-differently-signed binary landing in a bundle whose
// Info.plist is about to be rewritten.
func buildUnixRollbackScript(pid int, bak, currentExe string, relaunch bool, goarch string) string {
	exeQ := shellQuote(currentExe)
	bakQ := shellQuote(bak)
	plistSync := buildBundleInfoSync(exeQ)
	resign := buildBundleResign(exeQ, goarch)
	launch := buildRelaunchBlock(relaunch, "Starting restored version...", exeQ)
	return fmt.Sprintf(`#!/bin/sh
echo "Waiting for application to close..."
timeout=60
while kill -0 %d 2>/dev/null; do
    sleep 1
    timeout=$((timeout - 1))
    if [ "$timeout" -le 0 ]; then
        echo "Rollback timed out waiting for app to exit, aborting"
        exit 1
    fi
done
echo "Restoring previous version..."
if ! mv -f %s %s 2>/dev/null; then
    cp -f %s %s && rm -f %s
    if [ $? -ne 0 ]; then
        echo "Rollback failed!"
        exit 1
    fi
fi
chmod +x %s
%s
%s
%srm -f "$0"
`, pid, bakQ, exeQ, bakQ, exeQ, bakQ, exeQ, plistSync, resign, launch)
}

// ApplyUpdate launches a background /bin/sh script that: waits for the
// current process to exit (by PID, not pgrep -f which matches too wide),
// atomically renames the running binary to .bak, renames the downloaded
// payload into place, chmod +x, relaunches, and self-deletes.
//
// Rename (mv) is used instead of cp so the replacement is atomic: a failed
// second step leaves the .bak intact and the current binary untouched,
// rather than overwriting it halfway and leaving a corrupt executable.
// A 60s timeout guards against the wait loop hanging forever if the app
// fails to exit.
//
// Both the script and the payload it references get unpredictable
// CreateTemp-based names (see writeTempScript / secureUpdatePayload) instead
// of the old fixed /tmp paths, which were a symlink/TOCTOU hazard.
//
// opts decides how the script is launched and whether it restarts the binary
// afterwards; see ApplyOptions.
func (u *Updater) ApplyUpdate(opts ApplyOptions) error {
	currentExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get current program path: %w", err)
	}

	newExe := getUpdateFilePath()
	if _, err := os.Stat(newExe); err != nil {
		return fmt.Errorf("update file does not exist: %w", err)
	}

	// Compute the SHA256 of the downloaded update BEFORE writing the script.
	// DownloadUpdate already verified against the server-published hash;
	// this pre-copy hash is what the shell script compares the post-copy
	// bytes against, catching a partial copy or /tmp TOCTOU swap.
	expectedHash, err := sha256OfFile(newExe)
	if err != nil {
		return fmt.Errorf("failed to hash update file: %w", err)
	}

	// Move the payload off the fixed guessable name before the script
	// references it. On any later failure the payload is restored so the
	// user can retry ApplyUpdate without re-downloading.
	securePayload, err := secureUpdatePayload(newExe)
	if err != nil {
		return err
	}
	restorePayload := func() { os.Rename(securePayload, newExe) }

	bak := backupPath(currentExe)
	pid := os.Getpid()
	scriptContent := buildUnixUpdateScript(pid, currentExe, bak, securePayload, expectedHash, opts.Relaunch, runtime.GOARCH)

	scriptPath, err := writeTempScript("svc_updater_*.sh", scriptContent)
	if err != nil {
		restorePayload()
		return fmt.Errorf("failed to create update script: %w", err)
	}

	if err := startSwapScript("/bin/sh", []string{scriptPath}, opts); err != nil {
		os.Remove(scriptPath)
		restorePayload()
		return fmt.Errorf("failed to launch update script: %w", err)
	}

	u.rt.Quit()
	return nil
}

// RollbackUpdate restores the .bak binary created by the previous ApplyUpdate.
// Fails with a clear message if no backup exists (first install or user deleted it).
// Like ApplyUpdate, it shells out to a script that runs after the app closes,
// because the running binary cannot be overwritten on Unix while it's executing
// (the kernel keeps the inode alive, but copy semantics differ across FSes).
// The script gets an unpredictable CreateTemp-based name (see writeTempScript).
//
// opts decides how the script is launched and whether it restarts the binary
// afterwards; see ApplyOptions.
func (u *Updater) RollbackUpdate(opts ApplyOptions) error {
	currentExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get current program path: %w", err)
	}
	bak := findBackupPath(currentExe)
	if _, err := os.Stat(bak); err != nil {
		return apperr.New(apperr.NoBackup, map[string]string{"path": bak})
	}

	pid := os.Getpid()
	scriptContent := buildUnixRollbackScript(pid, bak, currentExe, opts.Relaunch, runtime.GOARCH)

	scriptPath, err := writeTempScript("svc_rollback_*.sh", scriptContent)
	if err != nil {
		return fmt.Errorf("failed to create rollback script: %w", err)
	}

	if err := startSwapScript("/bin/sh", []string{scriptPath}, opts); err != nil {
		os.Remove(scriptPath)
		return fmt.Errorf("failed to launch rollback script: %w", err)
	}

	u.rt.Quit()
	return nil
}
