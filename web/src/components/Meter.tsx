/**
 * A horizontal bar of `value` against `max`, with an optional tick for the usual amount.
 * Over the max, the bar is hatched, so "over" is not only a colour change.
 */
export function Meter({
  value,
  max,
  usual,
  color = 'var(--brand)',
  label,
}: {
  value: number
  max: number
  usual?: number
  color?: string
  /** Accessible description, e.g. "Food: $560 of $1,180 usual". */
  label: string
}) {
  const scale = Math.max(max, value, usual ?? 0, 1)
  const pct = (n: number) => `${Math.min(100, Math.max(0, (n / scale) * 100))}%`
  const over = value > max
  return (
    // biome-ignore lint/a11y/useSemanticElements: a native <meter> cannot draw the hatched over-state
    <div
      role="meter"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={max}
      aria-valuenow={value}
      className="relative h-2 rounded-sm bg-surface-2"
    >
      <i
        className="absolute inset-y-0 left-0 rounded-sm"
        style={{
          width: pct(value),
          background: over
            ? `repeating-linear-gradient(135deg, ${color} 0 5px, color-mix(in srgb, ${color} 55%, var(--surface)) 5px 8px)`
            : color,
        }}
      />
      {usual !== undefined && (
        <b
          aria-hidden="true"
          className="absolute -inset-y-1 w-0.5 rounded-sm bg-ink"
          style={{ left: pct(usual) }}
        />
      )}
    </div>
  )
}
