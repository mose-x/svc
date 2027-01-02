// Package apperr defines stable, machine-readable error codes for
// user-facing errors. The backend has no localization layer, so it emits a
// marker the frontend recognizes:
//
//	[svc:<code>]{"param":"value",...}
//
// The frontend (utils/error.ts) matches the marker and renders a translated
// message from its i18n catalog; unknown codes fall back to the raw text.
// Wrapped low-level causes (network, filesystem) stay plain English — their
// detail is dynamic and only useful for diagnostics.
package apperr

import (
	"encoding/json"
	"fmt"
)

// Code identifies a user-facing error class. Values become the i18n key
// suffix on the frontend ("errors.<code>"), so keep them short kebab-case.
type Code string

const (
	AppNotInitialized Code = "app-not-initialized"
	UnknownSdkType    Code = "unknown-sdk-type"
	PathNotExist      Code = "path-not-exist"
	NotInPath         Code = "not-in-path"
	HiddenCopy        Code = "hidden-copy"
	ManagedCopy       Code = "managed-copy"
	ProtectedImport   Code = "protected-import"
	ProtectedDir      Code = "protected-dir"
	ManagedDir        Code = "managed-dir"
	JdkRequired       Code = "jdk-required"
	SdkIncomplete     Code = "sdk-incomplete"
	ExecNotFound      Code = "exec-not-found"
	ExecTimeout       Code = "exec-timeout"
	ExecFailed        Code = "exec-failed"
	VersionParseFail  Code = "version-parse-fail"
	VersionMismatch   Code = "version-mismatch"
	ChecksumMismatch  Code = "checksum-mismatch"
	VersionDirMissing Code = "version-dir-missing"
	NoBackup          Code = "no-backup"
	NoAsset           Code = "no-asset"
	UpdateHttpStatus  Code = "update-http-status"
	TargetExists      Code = "target-exists"
	NestedDirs        Code = "nested-dirs"
	PathNotAbsolute   Code = "path-not-absolute"
	SystemDir         Code = "system-dir"
	NeedSdk           Code = "need-sdk"
	// PlatformUnsupported is raised when an SDK ships no prebuilt binaries for
	// the host's goos/goarch (Protocol Buffers has no windows/arm64 build).
	// The version list and the install both refuse with it before touching
	// the network, so the shell shows one translated sentence instead of a
	// transport error.
	PlatformUnsupported Code = "platform-unsupported"
	// PMBundled is raised when a package manager that ships inside its SDK is
	// asked to be installed anyway: npm comes with every Node.js and pip with
	// every Python, so there is nothing to fetch and the way to move either is
	// an update. Kept apart from NeedSdk, which means the SDK itself is absent
	// -- answering "install npm" with "install Node.js first" on a machine that
	// has Node.js sends the user after the wrong thing.
	PMBundled             Code = "pm-bundled"
	ComposerManual        Code = "composer-manual"
	UnknownPackageManager Code = "unknown-package-manager"
	PrivateIp             Code = "private-ip"
	HttpStatus            Code = "http-status"
	SchemeNotAllowed      Code = "scheme-not-allowed"
	InvalidPackageName    Code = "invalid-package-name"
	ProtectedPackage      Code = "protected-package"
	// CliNoDialog is raised by the CLI runtime when a service asks for a
	// file or directory picker. A terminal has no picker, and falling back
	// to a GUI dialog from a headless command is exactly the popup the CLI
	// contract forbids.
	CliNoDialog Code = "cli-no-dialog"
	// NoCachedVersions is raised by `svc versions --offline` when the version
	// list was never fetched, so there is nothing local to print. It is a
	// "not there" rather than a failure: the network was never consulted
	// because the caller forbade it.
	NoCachedVersions Code = "no-cached-versions"
	// OperationInProgress is raised by a mutating command that was told not to
	// wait (--no-wait) while another svc process holds the operation lock.
	// Retrying later succeeds without changing the command, which is what
	// separates it from every usage failure.
	OperationInProgress Code = "operation-in-progress"
	// ManagedSdk is raised when svc is asked to install or switch an SDK that an
	// external version manager already owns -- nvm-rust or nvm for Node.js. The
	// managed-copy and managed-dir refusals are about a copy on disk that must
	// not be imported; this one is about the machine, and it fires before
	// anything is downloaded.
	ManagedSdk Code = "managed-sdk"
	// ProjectHomeRefused is raised when a project operation would treat the
	// user's home directory as a project: $HOME/.svc.toml would pin every
	// terminal on the machine, and $HOME is nobody's repository.
	ProjectHomeRefused Code = "project-home-refused"
	// ProjectNotRegistered is raised by `svc project remove` for a directory
	// that is not in the project registry, so a mistyped path is visible
	// instead of a silent success.
	ProjectNotRegistered Code = "project-not-registered"
)

// New builds the marked error. params may be nil; values are interpolated
// into the translated message on the frontend. JSON keys are marshaled in
// sorted order, so identical calls produce identical text (testable).
func New(code Code, params map[string]string) error {
	if len(params) == 0 {
		return fmt.Errorf("[svc:%s]", string(code))
	}
	b, err := json.Marshal(params)
	if err != nil {
		// Unreachable for map[string]string, but never lose the code.
		return fmt.Errorf("[svc:%s]", string(code))
	}
	return fmt.Errorf("[svc:%s]%s", string(code), b)
}
