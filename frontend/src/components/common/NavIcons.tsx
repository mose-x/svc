import { useId } from 'react'

// The three top-level navigation glyphs (系统包管理 / 项目包管理 / 设置).
//
// The base shapes are from Lucide (ISC licence, lucide-static v0.469.0).
// `folder-cog` ships as-is; `package` (a cube = an SDK) and `settings` (a gear)
// are paired with the same little cog that folder-cog carries in its
// bottom-right corner. A mask cuts the base glyph out around the cog so the
// strokes never pile up -- the three then read as one family:
// "<thing> + a small gear" = go manage it.
const COG = (
  <>
    <circle cx="18" cy="18" r="3" />
    <path d="m21.7 19.4-.9-.3" />
    <path d="m15.2 16.9-.9-.3" />
    <path d="m16.6 21.7.3-.9" />
    <path d="m19.1 15.2.3-.9" />
    <path d="m19.6 21.7-.4-1" />
    <path d="m16.8 15.3-.4-1" />
    <path d="m14.3 19.6 1-.4" />
    <path d="m20.7 16.8 1-.4" />
  </>
)

interface NavIconProps {
  size?: number
}

const svgProps = (size: number) => ({
  width: size,
  height: size,
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 2,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
})

// 系统包管理: a package (cube) with the small cog.
export const SystemSdkIcon: React.FC<NavIconProps> = ({ size = 18 }) => {
  const cut = useId().replace(/[^a-zA-Z0-9_-]/g, '')
  return (
    <svg {...svgProps(size)}>
      <defs>
        <mask id={cut}>
          <rect x="0" y="0" width="24" height="24" fill="#fff" />
          <circle cx="18" cy="18" r="4.5" fill="#000" />
        </mask>
      </defs>
      <g mask={`url(#${cut})`}>
        <g transform="translate(-0.6 -1.2) scale(0.82)">
          <path d="M11 21.73a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73z" />
          <path d="M12 22V12" />
          <path d="m3.3 7 7.703 4.734a2 2 0 0 0 1.994 0L20.7 7" />
          <path d="m7.5 4.27 9 5.15" />
        </g>
      </g>
      {COG}
    </svg>
  )
}

// 项目包管理: folder-cog, exactly as the icon set draws it.
export const ProjectsIcon: React.FC<NavIconProps> = ({ size = 18 }) => (
  <svg {...svgProps(size)}>
    <circle cx="18" cy="18" r="3" />
    <path d="M10.3 20H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H20a2 2 0 0 1 2 2v3.3" />
    <path d="m21.7 19.4-.9-.3" />
    <path d="m15.2 16.9-.9-.3" />
    <path d="m16.6 21.7.3-.9" />
    <path d="m19.1 15.2.3-.9" />
    <path d="m19.6 21.7-.4-1" />
    <path d="m16.8 15.3-.4-1" />
    <path d="m14.3 19.6 1-.4" />
    <path d="m20.7 16.8 1-.4" />
  </svg>
)

// 设置: the big gear with the same small cog.
export const SettingsIcon: React.FC<NavIconProps> = ({ size = 18 }) => {
  const cut = useId().replace(/[^a-zA-Z0-9_-]/g, '')
  return (
    <svg {...svgProps(size)}>
      <defs>
        <mask id={cut}>
          <rect x="0" y="0" width="24" height="24" fill="#fff" />
          <circle cx="18" cy="18" r="4.4" fill="#000" />
        </mask>
      </defs>
      <g mask={`url(#${cut})`}>
        <g transform="translate(-0.4 -1) scale(0.8)">
          <path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z" />
          <circle cx="12" cy="12" r="3" />
        </g>
      </g>
      {COG}
    </svg>
  )
}
