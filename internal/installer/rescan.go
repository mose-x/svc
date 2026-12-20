package installer

import (
	"os"

	"svc/internal/apperr"
	"svc/internal/helpers"
	"svc/internal/logger"
	"svc/internal/sdk"
)

// RescanShims reconciles one SDK's recorded shims with what its active
// version's bin directories actually contain: tools installed after the
// install-time snapshot (pip install ruff, npm install -g yarn, gem install
// ...) gain a shim, stale entries lose theirs. This is the official remedy
// the shim gap report asked for; doctor and same-version switch call it, and
// the write-level startup refresh runs it for every active SDK.
func (s *Service) RescanShims(sdkTypeStr string) ([]string, []string, error) {
	if s.registry == nil || s.cfg == nil || s.shimMgr == nil {
		return nil, nil, apperr.New(apperr.AppNotInitialized, nil)
	}
	if err := helpers.ValidatePathSegment(sdkTypeStr); err != nil {
		return nil, nil, err
	}
	f := s.registry.Get(sdk.SdkType(sdkTypeStr))
	if f == nil {
		return nil, nil, apperr.New(apperr.UnknownSdkType, map[string]string{"sdk": sdkTypeStr})
	}
	version := s.cfg.GetActiveVersion(sdkTypeStr)
	if version == "" {
		return nil, nil, nil
	}
	if err := helpers.ValidatePathSegment(version); err != nil {
		return nil, nil, err
	}
	versionDir := s.cfg.SdkVersionDir(sdkTypeStr, version)
	if _, err := os.Stat(versionDir); err != nil {
		return nil, nil, nil
	}
	return s.shimMgr.RescanSdk(sdkTypeStr, versionDir, f.GetBinDirs())
}

// rescanAllShims runs RescanShims for every recorded SDK with an active
// version. Called at the end of RefreshStaleShims so a write-level startup
// (any CLI write command, GUI launch) heals post-install tools without the
// user remembering doctor.
func (s *Service) rescanAllShims() {
	if !s.shimMgr.ShimBinaryInstalled() {
		return
	}
	cfg := s.shimMgr.GetShimConfig()
	for sdkType, entry := range cfg.SdkTypes {
		version := s.cfg.GetActiveVersion(sdkType)
		if version == "" {
			continue
		}
		if err := helpers.ValidatePathSegment(sdkType); err != nil {
			continue
		}
		if err := helpers.ValidatePathSegment(version); err != nil {
			continue
		}
		versionDir := s.cfg.SdkVersionDir(sdkType, version)
		if _, err := os.Stat(versionDir); err != nil {
			continue
		}
		added, removed, err := s.shimMgr.RescanSdk(sdkType, versionDir, entry.BinDirs)
		if err != nil {
			logger.Warn("Shim rescan for %s failed: %v", sdkType, err)
			continue
		}
		if len(added) > 0 || len(removed) > 0 {
			logger.Info("Shim rescan for %s: +%d -%d", sdkType, len(added), len(removed))
		}
	}
}
