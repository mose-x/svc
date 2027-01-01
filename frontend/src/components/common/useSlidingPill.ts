import { useLayoutEffect, useState } from 'react'

// The "sliding pill": the blue rounded highlight that glides from one list row
// to the next instead of blinking on/off. Lists that want it mark each
// selectable row with `data-pill-key="<key>"`, give their scroll container
// `position: relative`, render the pill element inside it, and pass the
// current key + a signature that changes whenever the list itself changes.
export interface PillRect {
  x: number
  y: number
  w: number
  h: number
}

export interface SlidingPillState {
  rect: PillRect | null
  /** false until the first rect has been painted, so the caller can suppress
   * the transition on mount (the pill must not fly in from the corner). */
  animated: boolean
}

export function useSlidingPill(
  containerRef: React.RefObject<HTMLElement | null>,
  activeKey: string,
  signature: string,
): SlidingPillState {
  const [rect, setRect] = useState<PillRect | null>(null)
  const [animated, setAnimated] = useState(false)

  useLayoutEffect(() => {
    const container = containerRef.current
    if (!container) return
    const measure = () => {
      // Compared by attribute value rather than a CSS selector: project keys
      // are absolute paths and would need escaping in a selector.
      let active: HTMLElement | null = null
      const nodes = container.querySelectorAll<HTMLElement>('[data-pill-key]')
      for (let i = 0; i < nodes.length; i++) {
        if (nodes[i].getAttribute('data-pill-key') === activeKey) {
          active = nodes[i]
          break
        }
      }
      if (!active) {
        setRect(null)
        return
      }
      setRect({
        x: active.offsetLeft,
        y: active.offsetTop,
        w: active.offsetWidth,
        h: active.offsetHeight,
      })
    }
    measure()
    window.addEventListener('resize', measure)
    let observer: ResizeObserver | undefined
    if (typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(measure)
      observer.observe(container)
    }
    return () => {
      window.removeEventListener('resize', measure)
      observer?.disconnect()
    }
  }, [containerRef, activeKey, signature])

  useLayoutEffect(() => {
    if (rect && !animated) {
      const raf = window.requestAnimationFrame(() => setAnimated(true))
      return () => window.cancelAnimationFrame(raf)
    }
  }, [rect, animated])

  return { rect, animated }
}
