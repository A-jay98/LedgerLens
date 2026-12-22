/** A tiny line chart of `values` (oldest first). Decorative unless `label` is given. */
export function Spark({
  values,
  width = 96,
  height = 28,
  color = 'var(--brand)',
  label,
}: {
  values: number[]
  width?: number
  height?: number
  color?: string
  label?: string
}) {
  const pad = 2
  const min = Math.min(...values)
  const max = Math.max(...values)
  const span = max - min || 1
  const pts = values.map((v, i) => {
    const x = values.length > 1 ? pad + (i * (width - 2 * pad)) / (values.length - 1) : width / 2
    const y = height - pad - ((v - min) / span) * (height - 2 * pad)
    return [x, y] as const
  })
  const line = pts.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(' ')
  const last = pts[pts.length - 1]
  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      {pts.length > 1 && (
        <polyline
          points={line}
          fill="none"
          stroke={color}
          strokeWidth="1.8"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      )}
      {last && <circle cx={last[0]} cy={last[1]} r="2.4" fill={color} />}
    </svg>
  )
}
