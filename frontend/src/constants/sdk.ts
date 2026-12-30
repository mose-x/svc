// Shared SDK metadata for the frontend.
//
// Every fact here is DERIVED from internal/sdk/registry.json -- the same file
// the Go backend embeds -- so the two shells cannot disagree about what an SDK
// is called, what colour it is, or which group it belongs to. This is the same
// arrangement as frontend/src/i18n/*.json: one source, both shells, and a Go
// guard (internal/sdk/catalog_test.go) that fails if this file ever goes back to
// declaring its own maps. Do not re-declare them locally.
//
// Colors are brand/official hex values for each SDK's identity color. The `22`
// alpha suffix is appended at call sites (e.g. Sidebar chip backgrounds) rather
// than baked in here, so consumers can pick the opacity they need.

import registry from '../../../internal/sdk/registry.json'

export const sdkColors: Record<string, string> = Object.fromEntries(
  Object.entries(registry.sdks).map(([id, def]) => [id, def.color]),
)

// Human-readable display names for each SDK type. Consumers (PathModal,
// Sidebar, etc.) should use this instead of maintaining local name maps.
export const sdkDisplayNames: Record<string, string> = Object.fromEntries(
  Object.entries(registry.sdks).map(([id, def]) => [id, def.displayName]),
)

export interface SdkCategory {
  key: string
  sdkTypes: string[]
}

// The category grouping IS the display order: the backend's AllSdkTypes() is
// the concatenation of these lists, read from the same file.
export const SDK_CATEGORIES: SdkCategory[] = registry.categories.map((cat) => ({
  key: cat.key,
  sdkTypes: cat.sdks,
}))

// Display names for external version managers detected on PATH. The backend
// reports machine names ("nvm-rust", "nvm"); the UI shows user-facing labels.
// These label *other* projects' binaries, not SVC's SDKs, so they have no entry
// in the registry and stay here.
export const externalManagerNames: Record<string, string> = {
  'nvm-rust': 'nvm(nvm-rust)',
  nvm: 'nvm',
}

export const externalManagerName = (manager: string): string =>
  externalManagerNames[manager] || manager
