import { Tooltip } from 'antd'
import { useTranslation } from 'react-i18next'
import logoImg from '../../assets/logo.png'
import type { MenuTarget } from '../FloatingMenu/FloatingMenu'
import { ProjectsIcon, SettingsIcon, SystemSdkIcon } from './NavIcons'

// The header that tops every left column (the SDK list on the detail page,
// the settings nav, the Projects list):
//
//   [logo] SVC            [▣] [▤] [⚙]      <- brand (click = home) + the three
//   5/14 已配置                              top-level destinations
//
// The button of the page the header is on is rendered disabled (it is where
// you already are). The brand block is the way back to the home page.
export type NavSection = Exclude<MenuTarget, 'home'>

interface SidebarHeaderProps {
  /** Cache-busting version for the logo, when the caller knows it. */
  appVersion?: string
  /** Text under the brand line, e.g. "5/14 已配置". */
  trailing?: string
  /** Which page this header sits on; its own button is shown disabled. */
  active?: NavSection
  onHome?: () => void
  onNavigate?: (target: NavSection) => void
}

const SidebarHeader: React.FC<SidebarHeaderProps> = ({
  appVersion,
  trailing,
  active,
  onHome,
  onNavigate,
}) => {
  const { t } = useTranslation()
  const targets: {
    target: NavSection
    label: string
    icon: React.ReactNode
  }[] = [
    {
      target: 'system',
      label: t('menu.system'),
      icon: <SystemSdkIcon size={17} />,
    },
    {
      target: 'projects',
      label: t('menu.projects'),
      icon: <ProjectsIcon size={17} />,
    },
    {
      target: 'settings',
      label: t('menu.settings'),
      icon: <SettingsIcon size={17} />,
    },
  ]

  return (
    <div className="sidebar-header">
      <div className="sidebar-header-row">
        <button
          type="button"
          className="sidebar-brand"
          onClick={onHome}
          title={t('menu.home')}
          aria-label={t('menu.home')}
        >
          <img
            src={appVersion ? `${logoImg}?v=${appVersion}` : logoImg}
            alt="logo"
            className="sidebar-logo"
          />
          <h1>{t('app.title')}</h1>
        </button>
        <div className="sidebar-nav">
          {targets.map((item) => {
            const current = active === item.target
            const button = (
              <button
                type="button"
                className="sidebar-nav-btn"
                aria-label={item.label}
                aria-current={current ? 'page' : undefined}
                disabled={current}
                onClick={() => onNavigate?.(item.target)}
              >
                {item.icon}
              </button>
            )
            // A disabled button swallows mouse events, so no Tooltip wrapper
            // on the current page's own button.
            return current ? (
              <span key={item.target}>{button}</span>
            ) : (
              <Tooltip key={item.target} title={item.label}>
                {button}
              </Tooltip>
            )
          })}
        </div>
      </div>
      {trailing ? <p className="sidebar-count">{trailing}</p> : null}
    </div>
  )
}

export default SidebarHeader
