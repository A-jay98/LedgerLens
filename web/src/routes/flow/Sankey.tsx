import { useMemo, useState } from 'react'
import { ChartTip } from '../../components/ChartTip'
import { useSize } from '../../components/useSize'
import { formatDollars } from '../../lib/money'
import { type LinkIn, layoutFlow, type NodeIn, ribbonPath } from './layout'

const NODE_W = 12
const MIN_W = 560

/**
 * The diagram. Hand-written SVG; the maths is in layout.ts. Nodes with a `drill` are buttons.
 * Hovering or focusing a node or ribbon shows its amount and share; `ariaLabel` carries the
 * same information for screen readers, and the list view is the full text alternative.
 */
export function Sankey({
  nodes,
  links,
  base,
  height,
  ariaLabel,
  onDrill,
}: {
  nodes: NodeIn[]
  links: LinkIn[]
  /** The total that "share" is a share of. */
  base: number
  height: number
  ariaLabel: string
  onDrill?: (drill: string) => void
}) {
  const [ref, size] = useSize<HTMLDivElement>()
  const width = Math.max(MIN_W, size.width)
  const layout = useMemo(
    () =>
      layoutFlow(nodes, links, {
        width,
        height,
        nodeWidth: NODE_W,
        gap: 6,
        minHeight: 3,
        padLeft: 132,
        padRight: 150,
      }),
    [nodes, links, width, height],
  )
  const [tip, setTip] = useState<{ x: number; y: number; title: string; cents: number } | null>(
    null,
  )
  const byId = new Map(layout.nodes.map((n) => [n.id, n]))
  const [hot, setHot] = useState<string | null>(null)
  const show = (e: { clientX: number; clientY: number }, title: string, cents: number) => {
    const r = ref.current?.getBoundingClientRect()
    if (!r) return
    setTip({ x: e.clientX - r.left, y: e.clientY - r.top, title, cents })
  }
  const clear = () => {
    setTip(null)
    setHot(null)
  }
  const lit = (src: string, dst: string) => hot === null || hot === src || hot === dst
  const share = (c: number) => (base > 0 ? `${((c / base) * 100).toFixed(1)}%` : '')

  return (
    <div className="overflow-x-auto">
      <div ref={ref} className="relative" style={{ minWidth: MIN_W }}>
        {/* biome-ignore lint/a11y/useSemanticElements: the nodes inside are buttons, so this cannot be role="img" */}
        <svg
          viewBox={`0 0 ${width} ${height}`}
          width={width}
          height={height}
          role="group"
          aria-label={ariaLabel}
          className="block"
        >
          <title>{ariaLabel}</title>
          {layout.links.map((l) => {
            const s = byId.get(l.source)
            const t = byId.get(l.target)
            if (!s || !t) return null
            const on = hot === null || lit(l.source, l.target)
            return (
              // biome-ignore lint/a11y/noStaticElementInteractions: hover detail only; the list view has the numbers
              <path
                key={`${l.source}>${l.target}`}
                d={ribbonPath(l, s, t, NODE_W)}
                fill={l.color}
                opacity={hot === null ? 0.28 : on ? 0.55 : 0.08}
                onMouseMove={(e) => show(e, `${s.label} → ${t.label}`, l.value)}
                onMouseLeave={clear}
              />
            )
          })}
          {layout.nodes.map((n) => {
            const left = n.layer === 0
            const x = left ? n.x - 8 : n.x + NODE_W + 8
            const two = n.h >= 30
            const cy = n.y + n.h / 2
            const label = `${n.label}, ${formatDollars(n.value, { sign: 'signed' })}, ${share(n.value)}`
            const body = (
              <>
                <rect x={n.x} y={n.y} width={NODE_W} height={n.h} rx={2} fill={n.color} />
                {n.h >= 9 && (
                  <text
                    x={x}
                    y={two ? cy - 2 : cy + 4}
                    textAnchor={left ? 'end' : 'start'}
                    className="fill-ink text-[12px] font-medium"
                  >
                    {n.label}
                    <tspan
                      x={two ? x : undefined}
                      dx={two ? 0 : 6}
                      dy={two ? 16 : 0}
                      className="fill-ink-muted font-normal tabular-nums"
                    >
                      {formatDollars(n.value, { sign: 'signed' })}
                    </tspan>
                  </text>
                )}
              </>
            )
            const hover = {
              onMouseMove: (e: React.MouseEvent) => {
                setHot(n.id)
                show(e, n.label, n.value)
              },
              onMouseLeave: clear,
            }
            return n.drill && onDrill ? (
              // biome-ignore lint/a11y/useSemanticElements: an SVG group cannot be a <button>
              <g
                key={n.id}
                role="button"
                tabIndex={0}
                aria-label={`${label}. Drill in`}
                className="cursor-pointer outline-offset-2"
                onClick={() => onDrill(n.drill as string)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    onDrill(n.drill as string)
                  }
                }}
                onFocus={() => setHot(n.id)}
                onBlur={clear}
                {...hover}
              >
                {body}
              </g>
            ) : (
              // biome-ignore lint/a11y/noInteractiveElementToNoninteractiveRole: hover detail only
              <g key={n.id} role="img" aria-label={label} {...hover}>
                {body}
              </g>
            )
          })}
        </svg>
        <ChartTip at={tip ? { x: tip.x, y: tip.y } : null} width={width}>
          {tip && (
            <>
              <b className="block">{tip.title}</b>
              <span className="tabular-nums">
                {formatDollars(tip.cents, { sign: 'signed' })} · {share(tip.cents)}
              </span>
            </>
          )}
        </ChartTip>
      </div>
    </div>
  )
}
