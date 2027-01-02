import { useCallback, useEffect, useRef, useState } from 'react'
import { HomeOutlined, ReloadOutlined } from '@ant-design/icons'
import { useTranslation } from 'react-i18next'
import { ProjectsIcon, SettingsIcon, SystemSdkIcon } from '../common/NavIcons'
import HandleMenu from './HandleMenu'
import type { MenuMode } from './menuMode'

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
//
// While open, a large transparent hit circle (HIT across) sits behind the five
// buttons and is part of the same container. Without it the pointer crossing
// the gaps between circles fires mouseleave -> the menu closes -> the pointer
// is back on the clover -> the menu opens... a flicker loop that also made the
// satellites hard to hit.
export type MenuTarget = 'home' | 'system' | 'projects' | 'settings'

interface FloatingMenuProps {
  /** Which floating menu to show; "off" renders nothing at all. */
  mode: MenuMode
  /** The page currently shown; its satellite is highlighted. */
  active: MenuTarget
  onNavigate: (target: MenuTarget) => void
  onRefresh: () => void
}

const POS_KEY = 'svc.floatingMenu.pos'
const SIZE = 52 // collapsed clover / centre refresh circle
const SAT = 44 // one satellite
const RADIUS = 70 // centre -> satellite centre
const EDGE = 8 // minimum distance to the window edge
// The invisible circle that keeps the menu open while the pointer moves
// between the five buttons: the ring's outer diameter plus a little air.
const HIT = 2 * (RADIUS + SAT / 2) + 10

interface Pos {
  x: number
  y: number
}

// How far the expanded menu reaches past the anchor box on each side
// (half the anchor + radius + half a satellite).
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
    icon: <SystemSdkIcon size={20} />,
    key: 'menu.system',
  },
  {
    target: 'projects',
    side: 'bottom',
    icon: <ProjectsIcon size={20} />,
    key: 'menu.projects',
  },
  {
    target: 'settings',
    side: 'left',
    icon: <SettingsIcon size={20} />,
    key: 'menu.settings',
  },
]

// Where each caption sits: the centre + radius of the circle it belongs to,
// relative to the anchor box, so the label can be placed directly above the
// hovered circle (flipping below only when there is no room above).
const TIP_GEOM: Record<string, { cx: number; cy: number; r: number }> = {
  'menu.refresh': { cx: SIZE / 2, cy: SIZE / 2, r: SIZE / 2 },
  'menu.home': { cx: SIZE / 2, cy: SIZE / 2 - RADIUS, r: SAT / 2 },
  'menu.system': { cx: SIZE / 2 + RADIUS, cy: SIZE / 2, r: SAT / 2 },
  'menu.projects': { cx: SIZE / 2, cy: SIZE / 2 + RADIUS, r: SAT / 2 },
  'menu.settings': { cx: SIZE / 2 - RADIUS, cy: SIZE / 2, r: SAT / 2 },
}

// The free-floating clover: draggable, remembers its corner in localStorage.
const FreeMenu: React.FC<FloatingMenuProps> = ({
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
  // The caption shown above the ring while a circle is hovered. A plain
  // absolute element instead of antd's Tooltip: Tooltip's hover is driven by
  // rc-trigger and did not survive the open/close cycle of this menu (and it
  // stayed on screen after a click).
  const [tip, setTip] = useState<string | null>(null)
  const rootRef = useRef<HTMLDivElement | null>(null)
  const closeTimer = useRef<number | null>(null)
  // A drag ends with a click event on whatever was pressed (the clover, the
  // centre refresh, or the hit circle); that click must not toggle/refresh.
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

  // Leaving the hit circle closes the menu after a short grace period.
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
  const startDrag = (e: React.MouseEvent<HTMLElement>) => {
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

  const handleHitClick = () => {
    if (draggedRef.current) {
      draggedRef.current = false
      return
    }
    setOpen(false)
  }

  // Caption placement: right above the hovered circle; if the menu sits so
  // close to the top edge that the label would leave the window, below it.
  let tipStyle: React.CSSProperties | undefined
  const geom = tip ? TIP_GEOM[tip] : null
  if (geom) {
    const above = pos.y + geom.cy - geom.r >= 32
    tipStyle = {
      left: geom.cx,
      top: above ? geom.cy - geom.r - 8 : geom.cy + geom.r + 8,
      transform: above ? 'translate(-50%, -100%)' : 'translate(-50%, 0)',
    }
  }

  return (
    <div
      ref={rootRef}
      className={`floating-menu${open ? ' open' : ''}`}
      style={{ left: pos.x, top: pos.y }}
      onMouseEnter={openMenu}
      onMouseLeave={scheduleClose}
    >
      {/* The invisible circle the pointer may roam in without closing the
          menu. It only exists while open (CSS), so the collapsed clover does
          not block clicks on the page around it. */}
      <div
        className="fm-hit"
        aria-hidden="true"
        style={{
          width: HIT,
          height: HIT,
          left: (SIZE - HIT) / 2,
          top: (SIZE - HIT) / 2,
        }}
        onMouseDown={startDrag}
        onClick={handleHitClick}
      />

      {/* Centre: refresh (visible while the menu is expanded). */}
      <button
        type="button"
        className={`fm-circle fm-center${spinning ? ' spinning' : ''}`}
        aria-label={t('menu.refresh')}
        tabIndex={open ? 0 : -1}
        onMouseDown={startDrag}
        onMouseEnter={() => setTip('menu.refresh')}
        onMouseLeave={() => setTip(null)}
        onClick={handleRefresh}
      >
        <ReloadOutlined spin={spinning} />
      </button>

      {SATELLITES.map((s) => (
        <button
          key={s.target}
          type="button"
          className={`fm-circle fm-sat ${s.side}${active === s.target ? ' active' : ''}`}
          aria-label={t(s.key)}
          tabIndex={open ? 0 : -1}
          onMouseEnter={() => setTip(s.key)}
          onMouseLeave={() => setTip(null)}
          onClick={() => {
            onNavigate(s.target)
            setOpen(false)
            setTip(null)
          }}
        >
          {s.icon}
        </button>
      ))}

      {open && tip && tipStyle && (
        <div className="fm-tip" role="tooltip" style={tipStyle}>
          {t(tip)}
        </div>
      )}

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
          width="24"
          height="24"
          viewBox="0 0 24 24"
          fill="currentColor"
          aria-hidden="true"
        >
          <rect x="2" y="2" width="8.6" height="8.6" rx="3" />
          <rect x="13.4" y="2" width="8.6" height="8.6" rx="3" />
          <rect x="2" y="13.4" width="8.6" height="8.6" rx="3" />
          <rect x="13.4" y="13.4" width="8.6" height="8.6" rx="3" />
        </svg>
      </button>
    </div>
  )
}

// The mode switch lives outside the two menu components so each of them keeps
// a fixed hook order no matter how the setting changes at runtime.
const FloatingMenu: React.FC<FloatingMenuProps> = ({
  mode,
  active,
  onNavigate,
  onRefresh,
}) => {
  if (mode === 'off') return null
  if (mode === 'handle') {
    return (
      <HandleMenu
        active={active}
        onNavigate={onNavigate}
        onRefresh={onRefresh}
      />
    )
  }
  return (
    <FreeMenu
      mode={mode}
      active={active}
      onNavigate={onNavigate}
      onRefresh={onRefresh}
    />
  )
}

export default FloatingMenu
