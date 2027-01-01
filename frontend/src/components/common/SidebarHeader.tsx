import { useTranslation } from 'react-i18next'
import logoImg from '../../assets/logo.png'

interface SidebarHeaderProps {
  /** Cache-busting version for the logo, when the caller knows it. */
  appVersion?: string
  /** Text after the product name on the same line, e.g. "5/14 已配置". */
  trailing?: string
}

// The [logo] SVC …… line that tops every left column (the SDK list on the
// detail page, and the settings nav): one brand block in both places so the
// two sidebars read as the same component.
const SidebarHeader: React.FC<SidebarHeaderProps> = ({
  appVersion,
  trailing,
}) => {
  const { t } = useTranslation()
  return (
    <div className="sidebar-header">
      <img
        src={appVersion ? `${logoImg}?v=${appVersion}` : logoImg}
        alt="logo"
        className="sidebar-logo"
      />
      <h1>{t('app.title')}</h1>
      {trailing ? <span className="sidebar-count">{trailing}</span> : null}
    </div>
  )
}

export default SidebarHeader
