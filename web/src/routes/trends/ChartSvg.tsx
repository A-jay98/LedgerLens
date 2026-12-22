import type { ReactNode } from 'react'

/**
 * An SVG chart that reports which column the pointer is over. Pointer-only on purpose: every
 * chart has a table view with the same numbers, which is the keyboard and screen-reader way in.
 */
export function ChartSvg({
  width,
  height,
  label,
  pick,
  onActive,
  children,
}: {
  width: number
  height: number
  /** Describes the chart for screen readers; the table view has the details. */
  label: string
  /** Pointer x (in chart units) to a column index, or null. */
  pick: (x: number) => number | null
  onActive: (i: number | null) => void
  children: ReactNode
}) {
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      width={width}
      height={height}
      role="img"
      aria-label={label}
      className="block"
      onMouseMove={(e) => {
        const r = e.currentTarget.getBoundingClientRect()
        onActive(pick(((e.clientX - r.left) / (r.width || 1)) * width))
      }}
      onMouseLeave={() => onActive(null)}
    >
      {children}
    </svg>
  )
}
