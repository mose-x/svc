import { useRef } from 'react'
import { useSlidingPill } from '../common/useSlidingPill'

// The settings page's section nav: a stack of labels with a translucent
// "pill" that slides from the old item to the new one when you pick another
// section (and turns into a horizontal pill when the narrow-window media
// query lays the nav out as a top row -- see .sliding-nav in App.css).
//
// The measuring lives in useSlidingPill: the same hook drives the SDK list on
// the detail page and the Projects list, so all three left columns share one
// slide.
export interface SlidingNavItem {
  key: string
  label: React.ReactNode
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
          {item.label}
        </button>
      ))}
    </div>
  )
}

export default SlidingNav
