import { useLayoutEffect, useRef, useState } from 'react'

// The settings page's section nav: a stack of labels with a translucent
// "pill" that slides from the old item to the new one when you pick another
// section (and turns into a horizontal pill when the narrow-window media
// query lays the nav out as a top row -- see .sliding-nav in App.css).
//
// The pill is measured, not hard-coded: it takes the active button's
// offsetLeft/offsetTop/size, so it works for both orientations and does not
// care how many items there are. The first measurement is applied without a
// transition (class no-anim) so the pill does not fly in from the corner on
// mount.
export interface SlidingNavItem {
  key: string
  label: React.ReactNode
}

interface SlidingNavProps {
  items: SlidingNavItem[]
  activeKey: string
  onChange: (key: string) => void
}

interface Pill {
  x: number
  y: number
  w: number
  h: number
}

const SlidingNav: React.FC<SlidingNavProps> = ({
  items,
  activeKey,
  onChange,
}) => {
  const listRef = useRef<HTMLDivElement | null>(null)
  const [pill, setPill] = useState<Pill | null>(null)
  const [animated, setAnimated] = useState(false)

  useLayoutEffect(() => {
    const list = listRef.current
    if (!list) return
    const measure = () => {
      const active = list.querySelector<HTMLElement>(
        `[data-nav-key="${activeKey}"]`,
      )
      if (!active) return
      setPill({
        x: active.offsetLeft,
        y: active.offsetTop,
        w: active.offsetWidth,
        h: active.offsetHeight,
      })
    }
    measure()
    const onResize = () => measure()
    window.addEventListener('resize', onResize)
    let ro: ResizeObserver | undefined
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(measure)
      ro.observe(list)
    }
    return () => {
      window.removeEventListener('resize', onResize)
      ro?.disconnect()
    }
  }, [activeKey, items])

  // Turn transitions on only after the first paint of the pill.
  useLayoutEffect(() => {
    if (pill && !animated) {
      const raf = window.requestAnimationFrame(() => setAnimated(true))
      return () => window.cancelAnimationFrame(raf)
    }
  }, [pill, animated])

  return (
    <div className="sliding-nav" ref={listRef} role="tablist">
      {pill && (
        <span
          aria-hidden="true"
          className={`sliding-nav-pill${animated ? '' : ' no-anim'}`}
          style={{
            transform: `translate(${pill.x}px, ${pill.y}px)`,
            width: pill.w,
            height: pill.h,
          }}
        />
      )}
      {items.map((item) => (
        <button
          key={item.key}
          type="button"
          role="tab"
          aria-selected={item.key === activeKey}
          data-nav-key={item.key}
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
