/**
 * A sparkline that leaves a gap for a `null` (month without data) instead of drawing a zero.
 * `values` are oldest first; the last point is marked.
 */
export function GapSpark({
  values,
  width = 120,
  height = 36,
  color = 'var(--brand)',
  label,
}: {
  values: (number | null)[]
  width?: number
  height?: number
  color?: string
  label: string
}) {
  const pad = 3
  const real = values.filter((v): v is number => v !== null)
  if (real.length === 0) return null
  const min = Math.min(...real)
  const span = Math.max(...real) - min || 1
  const x = (i: number) =>
    values.length > 1 ? pad + (i * (width - 2 * pad)) / (values.length - 1) : width / 2
  const y = (v: number) => height - pad - ((v - min) / span) * (height - 2 * pad)
  const runs: { i: number; v: number }[][] = []
  values.forEach((v, i) => {
    if (v === null) return
    const run = runs[runs.length - 1]
    if (run && run[run.length - 1]?.i === i - 1) run.push({ i, v })
    else runs.push([{ i, v }])
  })
  const lastIdx = values.length - 1
  const lastV = values[lastIdx]
  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label={label}
      className="shrink-0"
    >
      {runs.map((run) =>
        run.length > 1 ? (
          <polyline
            key={run[0]?.i}
            points={run.map((p) => `${x(p.i).toFixed(1)},${y(p.v).toFixed(1)}`).join(' ')}
            fill="none"
            stroke={color}
            strokeWidth="2"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        ) : (
          <circle
            key={run[0]?.i}
            cx={x(run[0]?.i ?? 0)}
            cy={y(run[0]?.v ?? 0)}
            r="2"
            fill={color}
          />
        ),
      )}
      {lastV !== null && lastV !== undefined && (
        <circle cx={x(lastIdx)} cy={y(lastV)} r="3" fill={color} />
      )}
    </svg>
  )
}
