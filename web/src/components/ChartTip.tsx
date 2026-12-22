import type { ReactNode } from 'react'

/**
 * A tooltip placed at a point inside a `position: relative` chart wrapper.
 * It sits above the point and flips to the other side near the wrapper's edges.
 * Pass `at={null}` when nothing is hovered or focused. Charts should also expose the
 * same text without hover (aria-label, a table) since a tooltip is a mouse affordance.
 */
export function ChartTip({
  at,
  width,
  children,
}: {
  at: { x: number; y: number } | null
  /** Width of the wrapper, to keep the tip inside it. */
  width: number
  children: ReactNode
}) {
  if (!at) return null
  const flip = at.x > width * 0.6
  return (
    <div
      role="tooltip"
      className="pointer-events-none absolute z-10 w-max max-w-56 rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs shadow-[var(--shadow-pop)]"
      style={{
        left: at.x,
        top: Math.max(0, at.y - 8),
        transform: `translate(${flip ? 'calc(-100% - 8px)' : '8px'}, -100%)`,
      }}
    >
      {children}
    </div>
  )
}
