/**
 * Layout maths for the flow (sankey) diagram. Pure: values in, rectangles and ribbons out.
 *
 * - Links with no positive value, and nodes left with no positive link, are dropped and
 *   returned in `dropped`, so the screen can list them instead of silently hiding them.
 * - A node's value is the larger of what flows in and what flows out, so totals are conserved
 *   per column even when a child was dropped.
 * - Every column uses one scale `k` (pixels per cent) so heights are comparable across the
 *   diagram. A node never gets less than `minHeight`; `k` shrinks until each column fits.
 */
export type NodeIn = {
  id: string
  label: string
  layer: number
  /** CSS colour (a `var(--…)`). */
  color: string
  /** What clicking the node drills into, if anything. */
  drill?: string
}
export type LinkIn = { source: string; target: string; value: number }

export type PlacedNode = NodeIn & { value: number; x: number; y: number; h: number }
export type PlacedLink = LinkIn & {
  /** Top edge where the ribbon leaves the source and arrives at the target. */
  sy: number
  ty: number
  /** Ribbon thickness. */
  h: number
  color: string
}
export type Dropped = {
  id: string
  label: string
  value: number
  reason: 'not_positive' | 'no_flow'
}

export type LayoutOpts = {
  width: number
  height: number
  nodeWidth?: number
  gap?: number
  minHeight?: number
  padLeft?: number
  padRight?: number
}

export type Layout = {
  nodes: PlacedNode[]
  links: PlacedLink[]
  dropped: Dropped[]
  /** Pixels per cent. */
  scale: number
}

/** Largest k so that the column's nodes (each at least minHeight) plus gaps fit in `height`. */
function fitScale(values: number[], height: number, gap: number, minHeight: number): number {
  const room = height - gap * Math.max(0, values.length - 1)
  const used = (k: number) => values.reduce((s, v) => s + Math.max(minHeight, v * k), 0)
  if (values.length === 0) return Number.POSITIVE_INFINITY
  if (used(0) >= room) return 0
  let lo = 0
  let hi = room / Math.min(...values)
  for (let i = 0; i < 60; i++) {
    const mid = (lo + hi) / 2
    if (used(mid) <= room) lo = mid
    else hi = mid
  }
  return lo
}

export function layoutFlow(nodesIn: NodeIn[], linksIn: LinkIn[], o: LayoutOpts): Layout {
  const nodeWidth = o.nodeWidth ?? 12
  let gap = o.gap ?? 6
  let minHeight = o.minHeight ?? 3
  const padLeft = o.padLeft ?? 0
  const padRight = o.padRight ?? 0

  const dropped: Dropped[] = []
  const known = new Map(nodesIn.map((n) => [n.id, n]))
  const links: LinkIn[] = []
  for (const l of linksIn) {
    if (!known.has(l.source) || !known.has(l.target)) continue
    if (!(l.value > 0)) {
      const n = known.get(l.target) as NodeIn
      dropped.push({ id: n.id, label: n.label, value: l.value, reason: 'not_positive' })
      continue
    }
    links.push(l)
  }

  const inV = new Map<string, number>()
  const outV = new Map<string, number>()
  for (const l of links) {
    outV.set(l.source, (outV.get(l.source) ?? 0) + l.value)
    inV.set(l.target, (inV.get(l.target) ?? 0) + l.value)
  }
  const live: PlacedNode[] = []
  for (const n of nodesIn) {
    const value = Math.max(inV.get(n.id) ?? 0, outV.get(n.id) ?? 0)
    if (value > 0) live.push({ ...n, value, x: 0, y: 0, h: 0 })
    else if (!dropped.some((d) => d.id === n.id))
      dropped.push({ id: n.id, label: n.label, value: 0, reason: 'no_flow' })
  }
  if (live.length === 0) return { nodes: [], links: [], dropped, scale: 0 }

  const layers = Math.max(...live.map((n) => n.layer)) + 1
  // Crowded columns: squeeze the gaps first, then the minimum height, so a column always fits.
  const crowd = Math.max(
    ...Array.from({ length: layers }, (_, i) => live.filter((n) => n.layer === i).length),
  )
  if (crowd > 1) {
    gap = Math.max(0, Math.min(gap, (o.height - crowd * minHeight) / (crowd - 1)))
    minHeight = Math.min(minHeight, (o.height - gap * (crowd - 1)) / crowd)
  }
  const columns = Array.from({ length: layers }, (_, i) => live.filter((n) => n.layer === i))
  const scale = Math.min(
    ...columns
      .filter((c) => c.length)
      .map((c) =>
        fitScale(
          c.map((n) => n.value),
          o.height,
          gap,
          minHeight,
        ),
      ),
  )

  const span = o.width - padLeft - padRight - nodeWidth
  for (const [i, col] of columns.entries()) {
    const x = padLeft + (layers === 1 ? 0 : (span * i) / (layers - 1))
    const total = col.reduce((s, n) => s + Math.max(minHeight, n.value * scale), 0)
    let y = (o.height - total - gap * Math.max(0, col.length - 1)) / 2
    for (const n of col) {
      n.x = x
      n.y = y
      n.h = Math.max(minHeight, n.value * scale)
      y += n.h + gap
    }
  }

  const byId = new Map(live.map((n) => [n.id, n]))
  const placed: PlacedLink[] = links
    .filter((l) => byId.has(l.source) && byId.has(l.target))
    .map((l) => ({
      ...l,
      sy: 0,
      ty: 0,
      h: l.value * scale,
      color: (byId.get(l.target) as PlacedNode).color,
    }))
  for (const n of live) {
    let y = n.y
    for (const l of placed
      .filter((l) => l.source === n.id)
      .sort(
        (a, b) => (byId.get(a.target) as PlacedNode).y - (byId.get(b.target) as PlacedNode).y,
      )) {
      l.sy = y
      y += l.h
    }
    y = n.y
    for (const l of placed
      .filter((l) => l.target === n.id)
      .sort(
        (a, b) => (byId.get(a.source) as PlacedNode).y - (byId.get(b.source) as PlacedNode).y,
      )) {
      l.ty = y
      y += l.h
    }
  }
  return { nodes: live, links: placed, dropped, scale }
}

/** SVG path of a ribbon between two nodes' edges. */
export function ribbonPath(
  l: PlacedLink,
  source: PlacedNode,
  target: PlacedNode,
  nodeWidth: number,
) {
  const x0 = source.x + nodeWidth
  const x1 = target.x
  const xm = (x0 + x1) / 2
  const h = Math.max(1, l.h)
  return `M${x0},${l.sy}C${xm},${l.sy} ${xm},${l.ty} ${x1},${l.ty}L${x1},${l.ty + h}C${xm},${l.ty + h} ${xm},${l.sy + h} ${x0},${l.sy + h}Z`
}
