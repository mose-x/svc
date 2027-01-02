// The three floating-navigation modes the Settings page offers. "off" is the
// default: the header buttons on every page already cover navigation, so the
// floating menu is opt-in. "free" is the draggable clover; "handle" is the
// compass tab that peeks out of the top edge.
export type MenuMode = 'off' | 'free' | 'handle'

// Anything that is not one of the two real modes reads as "off" -- the same
// rule config.NormalizeFloatingMenu applies on the Go side.
export function normalizeMenuMode(value: unknown): MenuMode {
  return value === 'free' || value === 'handle' ? value : 'off'
}
