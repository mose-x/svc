import { useRef } from 'react'
import { useSlidingPill } from '../common/useSlidingPill'

// The settings page's section nav. It is built from the same parts as the SDK
// list on the detail page -- a 36px tinted icon chip, a 14px label, the same
// row padding and margins -- with a pill that slides from the old row to the
// new one when another section is picked (see .sliding-nav in App.css).
export interface SlidingNavItem {
  key: string
  label: string
  icon: React.ReactNode
  color: string
}

interface SlidingNavProps {
  items: SlidingNavItem[]
  activeKey: string
  onChange: (key: string) => void
}

const SlidingNav: React.FC<SlidingNavProps> = ({
  items,
  activeKey,
  onChange,
}) => {
  const listRef = useRef<HTMLDivElement | null>(null)
  const { rect, animated } = useSlidingPill(
    listRef,
    activeKey,
    items.map((item) => item.key).join('|'),
  )

  return (
    <div className="sliding-nav" ref={listRef} role="tablist">
      {rect && (
        <span
          aria-hidden="true"
          className={`sliding-nav-pill${animated ? '' : ' no-anim'}`}
          style={{
            transform: `translate(${rect.x}px, ${rect.y}px)`,
            width: rect.w,
            height: rect.h,
          }}
        />
      )}
      {items.map((item) => (
        <button
          key={item.key}
          type="button"
          role="tab"
          aria-selected={item.key === activeKey}
          data-pill-key={item.key}
          className={`sliding-nav-item${item.key === activeKey ? ' active' : ''}`}
          onClick={() => onChange(item.key)}
        >
          <span
            className="sdk-item-icon"
            style={{ background: `${item.color}22`, color: item.color }}
          >
            {item.icon}
          </span>
          <span className="sliding-nav-label">{item.label}</span>
        </button>
      ))}
    </div>
  )
}

export default SlidingNav
