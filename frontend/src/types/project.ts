// Project-scoped pin types -- the TypeScript mirror of internal/project's
// Resolution and View. The GUI reads them through GetProjects(), the same
// document `svc list --project --json` prints, so a project is described the
// same way in both shells.

import { SdkType } from './sdk'

export interface ProjectResolution {
  sdk: SdkType
  displayName: string
  // The version the project's .svc.toml pins; "" when it pins nothing.
  projectVersion: string
  // The globally active version; "" when none is set.
  globalVersion: string
  // What a command run in the project executes: the pin, else the global one.
  effectiveVersion: string
  source: 'project' | 'global' | 'none'
  installed: boolean
  // A pin whose version is not installed -- the shim refuses to run it.
  missing: boolean
}

export interface ProjectView {
  path: string
  name: string
  file: string
  hasFile: boolean
  pins: Record<string, string>
  sdks: ProjectResolution[]
  error?: string
  // The registered directory itself is gone (prunable), as opposed to `error`
  // on its own which may just be a malformed .svc.toml in an existing folder.
  missing?: boolean
}
