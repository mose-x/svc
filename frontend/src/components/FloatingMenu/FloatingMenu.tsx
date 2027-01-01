import { useCallback, useEffect, useRef, useState } from 'react'
import { Tooltip } from 'antd'
import {
  DeploymentUnitOutlined,
  FolderOutlined,
  HomeOutlined,
  ReloadOutlined,
  SettingOutlined,
} from '@ant-design/icons'
import { useTranslation } from 'react-i18next'

// The floating radial menu that replaced the four sidebar-header buttons.
//
// Collapsed it is a "clover": four rounded tiles in a 2x2 grid, parked in the
// bottom-left corner and draggable anywhere (the position is remembered in
// localStorage). On hover -- or on click, for keyboard and touch -- the four
// tiles fly out to the four cardinal points around a centre refresh button:
//
//            Home
//   Settings  (⟳)  System packages
//         Project packages
//
// That is the same four destinations the old header offered (home, system SDKs,
// projects, settings) plus the refresh that used to sit next to them, laid out
// as five circles instead of a pie so every target stays a full-size hit area.
export type MenuTarget = 'home' | 'system' | 'projects' | 'settings'

interface FloatingMenuProps {
  /** The page currently shown; its satellite is highlighted. */
  active: MenuTarget
  onNavigate: (target: MenuTarget) => void
  onRefresh: () => void
}

const POS_KEY = 'svc.floatingMenu.pos'
const SIZE = 44 // collapsed clover / centre refresh circle
const SAT = 36 // one satellite
const RADIUS = 58 // centre -> satellite centre
const EDGE = 8 // minimum distance to the window edge

interface Pos {
  x: number
  y: number
}

// How far the expanded menu reaches past the 44px anchor box on each side
// (centre 22 + radius 58 + half a satellite 18 - half the anchor 22).
const OVERHANG = RADIUS + SAT / 2 - SIZE / 2

// The anchor is kept far enough from every edge that the expanded ring always
// fits on screen. Clamping the *anchor* (rather than shifting the menu while it
// is open) is what keeps the clover under the pointer: a menu that jumped away
// from the cursor on hover would fire mouseleave and collapse on the spot.
function clampPos(p: Pos): Pos {
  const margin = EDGE + OVERHANG
  const maxX = Math.max(margin, window.innerWidth - SIZE - margin)
  const maxY = Math.max(margin, window.innerHeight - SIZE - margin)
  return {
    x: Math.min(Math.max(margin, p.x), maxX),
    y: Math.min(Math.max(margin, p.y), maxY),
  }
}

function defaultPos(): Pos {
  return clampPos({ x: 20, y: window.innerHeight - SIZE - 20 })
}

function loadPos(): Pos {
  try {
    const raw = window.localStorage.getItem(POS_KEY)
    if (raw) {
      const p = JSON.parse(raw) as Partial<Pos>
      if (typeof p.x === 'number' && typeof p.y === 'number') {
        return clampPos({ x: p.x, y: p.y })
      }
    }
  } catch {
    // localStorage can be unavailable (private mode); the corner will do.
  }
  return defaultPos()
}

const SATELLITES: {
  target: MenuTarget
  side: 'top' | 'right' | 'bottom' | 'left'
  icon: React.ReactNode
  key: 'menu.home' | 'menu.system' | 'menu.projects' | 'menu.settings'
}[] = [
  { target: 'home', side: 'top', icon: <HomeOutlined />, key: 'menu.home' },
  {
    target: 'system',
    side: 'right',
    icon: <DeploymentUnitOutlined />,
    key: 'menu.system',
  },
  {
    target: 'projects',
    side: 'bottom',
    icon: <FolderOutlined />,
    key: 'menu.projects',
  },
  {
    target: 'settings',
    side: 'left',
    icon: <SettingOutlined />,
    key: 'menu.settings',
  },
]

const FloatingMenu: React.FC<FloatingMenuProps> = ({
  active,
  onNavigate,
  onRefresh,
}) => {
  const { t } = useTranslation()
  const [pos, setPos] = useState<Pos>(() =>
    typeof window === 'undefined' ? { x: 20, y: 700 } : loadPos(),
  )
  const [open, setOpen] = useState(false)
  const [spinning, setSpinning] = useState(false)
  const rootRef = useRef<HTMLDivElement | null>(null)
  const closeTimer = useRef<number | null>(null)
  // A drag ends with a click event on whatever was pressed (the clover, or the
  // centre refresh while the menu is open); that click must not toggle/refresh.
  const draggedRef = useRef(false)
  // While a drag is in progress the menu must not close just because the
  // pointer wandered off it (it is being moved, after all).
  const draggingRef = useRef(false)

  const clearCloseTimer = useCallback(() => {
    if (closeTimer.current != null) {
      window.clearTimeout(closeTimer.current)
      closeTimer.current = null
    }
  }, [])

  const openMenu = useCallback(() => {
    clearCloseTimer()
    setOpen(true)
  }, [clearCloseTimer])

  // Leaving the menu closes it after a short grace period: crossing the gap
  // between the centre circle and a satellite fires mouseleave, and the menu
  // must survive that.
  const scheduleClose = useCallback(() => {
    if (draggingRef.current) return
    clearCloseTimer()
    closeTimer.current = window.setTimeout(() => setOpen(false), 220)
  }, [clearCloseTimer])

  useEffect(() => {
    if (!open) return
    const onMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    window.addEventListener('mousedown', onMouseDown, true)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('mousedown', onMouseDown, true)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [open])

  useEffect(() => {
    const onResize = () => setPos((p) => clampPos(p))
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [])

  useEffect(() => () => clearCloseTimer(), [clearCloseTimer])

  // Mouse events rather than pointer events: WebKitGTK is the one webview in
  // the trio whose pointer-event delivery while a button is held is not
  // dependable, and a drag that only works on two platforms is worse than none.
  const startDrag = (e: React.MouseEvent<HTMLButtonElement>) => {
    if (e.button !== 0) return
    e.preventDefault() // no text selection while dragging
    draggingRef.current = true
    const startX = e.clientX
    const startY = e.clientY
    const orig = pos
    let moved = false
    const onMove = (ev: MouseEvent) => {
      const dx = ev.clientX - startX
      const dy = ev.clientY - startY
      if (!moved && Math.hypot(dx, dy) > 4) moved = true
      if (moved) setPos(clampPos({ x: orig.x + dx, y: orig.y + dy }))
    }
    const onUp = () => {
      window.removeEventListener('mousemove', onMove)
      window.removeEventListener('mouseup', onUp)
      draggingRef.current = false
      if (!moved) return
      draggedRef.current = true
      // Persist whatever the last move produced (state updater reads it).
      setPos((p) => {
        try {
          window.localStorage.setItem(POS_KEY, JSON.stringify(p))
        } catch {
          // not fatal: the menu just forgets where it was.
        }
        return p
      })
    }
    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', onUp)
  }

  const handleToggleClick = () => {
    if (draggedRef.current) {
      draggedRef.current = false
      return
    }
    setOpen(true)
  }

  const handleRefresh = () => {
    if (draggedRef.current) {
      draggedRef.current = false
      return
    }
    if (spinning) return
    setSpinning(true)
    onRefresh()
    window.setTimeout(() => setSpinning(false), 700)
  }

  return (
    <div
      ref={rootRef}
      className={`floating-menu${open ? ' open' : ''}`}
      style={{ left: pos.x, top: pos.y }}
      onMouseEnter={openMenu}
      onMouseLeave={scheduleClose}
    >
      {/* Centre: refresh (visible while the menu is expanded). */}
      <Tooltip title={t('menu.refresh')}>
        <button
          type="button"
          className={`fm-circle fm-center${spinning ? ' spinning' : ''}`}
          aria-label={t('menu.refresh')}
          tabIndex={open ? 0 : -1}
          onMouseDown={startDrag}
          onClick={handleRefresh}
        >
          <ReloadOutlined spin={spinning} />
        </button>
      </Tooltip>

      {SATELLITES.map((s) => (
        <Tooltip key={s.target} title={t(s.key)}>
          <button
            type="button"
            className={`fm-circle fm-sat ${s.side}${active === s.target ? ' active' : ''}`}
            aria-label={t(s.key)}
            tabIndex={open ? 0 : -1}
            onClick={() => {
              onNavigate(s.target)
              setOpen(false)
            }}
          >
            {s.icon}
          </button>
        </Tooltip>
      ))}

      {/* Collapsed: the clover. It stays mounted so it can fade while the
          ring unfolds; pointer-events are switched off while open. */}
      <button
        type="button"
        className="fm-toggle"
        aria-label={t('app.title')}
        aria-haspopup="true"
        aria-expanded={open}
        tabIndex={open ? -1 : 0}
        onMouseDown={startDrag}
        onClick={handleToggleClick}
        onFocus={openMenu}
      >
        <svg
          width="20"
          height="20"
          viewBox="0 0 20 20"
          fill="currentColor"
          aria-hidden="true"
        >
          <rect x="1.5" y="1.5" width="7.2" height="7.2" rx="2.6" />
          <rect x="11.3" y="1.5" width="7.2" height="7.2" rx="2.6" />
          <rect x="1.5" y="11.3" width="7.2" height="7.2" rx="2.6" />
          <rect x="11.3" y="11.3" width="7.2" height="7.2" rx="2.6" />
        </svg>
      </button>
    </div>
  )
}

export default FloatingMenu
