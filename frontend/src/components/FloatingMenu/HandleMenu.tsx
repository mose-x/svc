import { useCallback, useEffect, useRef, useState } from 'react'
import { HomeOutlined, ReloadOutlined } from '@ant-design/icons'
import { useTranslation } from 'react-i18next'
import { ProjectsIcon, SettingsIcon, SystemSdkIcon } from '../common/NavIcons'
import type { MenuTarget } from './FloatingMenu'

// The "handle" mode of the optional floating menu (Settings > Floating menu >
// 顶部拉手). Instead of a clover that follows the pointer, a compass knob is
// docked at the top centre of the window with about a quarter of it tucked
// above the content edge. Clicking it slides the knob fully into view and
// drops a tray with the same five actions the clover offers -- the four
// destinations plus refresh. Clicking one of them (or anywhere else, or Esc)
// folds the tray back up.
//
// The captions sit BELOW the circles (the clover's sit above): the tray hangs
// from the top edge where the knob + window edge leave no room above.

interface HandleMenuProps {
  active: MenuTarget
  onNavigate: (target: MenuTarget) => void
  onRefresh: () => void
}

const NAV_ITEMS: {
  target: MenuTarget
  labelKey: 'menu.home' | 'menu.system' | 'menu.projects' | 'menu.settings'
  icon: React.ReactNode
}[] = [
  { target: 'home', labelKey: 'menu.home', icon: <HomeOutlined /> },
  {
    target: 'system',
    labelKey: 'menu.system',
    icon: <SystemSdkIcon size={20} />,
  },
  {
    target: 'projects',
    labelKey: 'menu.projects',
    icon: <ProjectsIcon size={20} />,
  },
  {
    target: 'settings',
    labelKey: 'menu.settings',
    icon: <SettingsIcon size={20} />,
  },
]

const HandleMenu: React.FC<HandleMenuProps> = ({
  active,
  onNavigate,
  onRefresh,
}) => {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [spinning, setSpinning] = useState(false)
  const rootRef = useRef<HTMLDivElement | null>(null)
  const spinTimer = useRef<number | null>(null)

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

  useEffect(
    () => () => {
      if (spinTimer.current != null) window.clearTimeout(spinTimer.current)
    },
    [],
  )

  const pick = useCallback(
    (target: MenuTarget) => {
      onNavigate(target)
      setOpen(false)
    },
    [onNavigate],
  )

  // Refresh keeps the tray up just long enough to see the icon spin, then
  // folds it away so the page it refreshed is unobstructed.
  const handleRefresh = () => {
    if (spinning) return
    setSpinning(true)
    onRefresh()
    spinTimer.current = window.setTimeout(() => {
      setSpinning(false)
      setOpen(false)
    }, 650)
  }

  return (
    <div ref={rootRef} className={`handle-menu${open ? ' open' : ''}`}>
      <button
        type="button"
        className="hm-knob"
        aria-label={t('settings.floatingMenu')}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <svg
          width="20"
          height="20"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <circle cx="12" cy="12" r="10" />
          <polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76" />
        </svg>
      </button>

      <div className="hm-tray" role="menu" aria-hidden={!open}>
        {NAV_ITEMS.map((item) => (
          <button
            key={item.target}
            type="button"
            role="menuitem"
            className={`hm-btn${active === item.target ? ' active' : ''}`}
            aria-label={t(item.labelKey)}
            data-tip={t(item.labelKey)}
            tabIndex={open ? 0 : -1}
            onClick={() => pick(item.target)}
          >
            {item.icon}
          </button>
        ))}
        <span className="hm-sep" aria-hidden="true" />
        <button
          type="button"
          role="menuitem"
          className={`hm-btn${spinning ? ' spinning' : ''}`}
          aria-label={t('menu.refresh')}
          data-tip={t('menu.refresh')}
          tabIndex={open ? 0 : -1}
          onClick={handleRefresh}
        >
          <ReloadOutlined spin={spinning} />
        </button>
      </div>
    </div>
  )
}

export default HandleMenu
