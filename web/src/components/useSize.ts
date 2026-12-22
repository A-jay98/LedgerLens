import { useEffect, useRef, useState } from 'react'

/** Width and height of an element, kept current (for charts that draw at their own size). */
export function useSize<T extends HTMLElement = HTMLDivElement>(initial = { width: 0, height: 0 }) {
  const ref = useRef<T>(null)
  const [size, setSize] = useState(initial)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const read = () => {
      const { width, height } = el.getBoundingClientRect()
      setSize((s) => (s.width === width && s.height === height ? s : { width, height }))
    }
    read()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(read)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return [ref, size] as const
}
