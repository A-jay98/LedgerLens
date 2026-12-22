/**
 * Turns the Flow API answer into the nodes and links of the diagram, and the rows of its
 * list view. Pure, so the roll-up and the conservation rules are tested without a screen.
 *
 * API amounts are positive for spending and income; a refund can make a category negative.
 * Categories arrive with their own direct spend; the tree is rolled up here.
 */
import type { components } from '../../api/schema'
import { type CategoryIndex, colorVar } from '../../lib/categories'
import type { LinkIn, NodeIn } from './layout'

export type Flow = components['schemas']['FlowSummary']
export type Mode = 'inout' | 'accounts'

export const UNCATEGORISED = '__none'
const HUB = 'hub'
const KEPT = 'kept'
const SHORT = 'shortfall'

export type Graph = {
  nodes: NodeIn[]
  links: LinkIn[]
  /** Category ids the diagram can drill into have `drill` set on their node. */
  inCents: number
  outCents: number
}

export type Row = {
  /** Category id, or UNCATEGORISED. */
  id: string
  name: string
  cents: number
  color: string
  icon?: string
  /** True when it has subcategories to drill into. */
  hasChildren: boolean
  /** The parent's own spend, which has nowhere further to go. */
  direct?: boolean
}

const cid = (id?: string) => id ?? UNCATEGORISED

/** Direct spend per category id, with uncategorised under UNCATEGORISED. */
export function ownByCategory(flow: Flow): Map<string, number> {
  const own = new Map<string, number>()
  for (const c of flow.categories)
    own.set(cid(c.categoryId), (own.get(cid(c.categoryId)) ?? 0) + c.cents)
  return own
}

/** Rolled-up totals for every category, uncategorised included. */
export function rolledUp(flow: Flow, index: CategoryIndex): Map<string, number> {
  const own = ownByCategory(flow)
  const total = index.rollUp(own)
  // Categories the index does not know (archived and gone) are kept as they are.
  for (const [id, v] of own) if (!total.has(id)) total.set(id, v)
  return total
}

/** The rows shown under `parent` (undefined: top-level). Biggest first, uncategorised last. */
export function rowsFor(flow: Flow, index: CategoryIndex, parent?: string): Row[] {
  const totals = rolledUp(flow, index)
  const own = ownByCategory(flow)
  const out: Row[] = []
  const kids = parent ? index.childrenOf(parent) : index.tree.map((n) => n.category)
  if (parent && kids.length === 0) return []
  for (const c of kids) {
    const cents = totals.get(c.id) ?? 0
    out.push({
      id: c.id,
      name: c.name,
      cents,
      color: index.color(c.id),
      icon: c.icon,
      hasChildren: index.childrenOf(c.id).length > 0,
    })
  }
  if (parent) {
    const direct = own.get(parent) ?? 0
    if (direct !== 0)
      out.push({
        id: parent,
        name: `${index.byId.get(parent)?.name ?? 'Other'} (directly)`,
        cents: direct,
        color: index.color(parent),
        hasChildren: false,
        direct: true,
      })
  } else if (own.has(UNCATEGORISED)) {
    out.push({
      id: UNCATEGORISED,
      name: 'Uncategorised',
      cents: own.get(UNCATEGORISED) ?? 0,
      color: colorVar(0),
      hasChildren: false,
    })
  }
  return out.filter((r) => r.cents !== 0).sort((a, b) => b.cents - a.cents)
}

/** Total spent under `parent`, or in the whole month. */
export function spentUnder(flow: Flow, index: CategoryIndex, parent?: string): number {
  if (parent) return rolledUp(flow, index).get(parent) ?? 0
  return rowsFor(flow, index).reduce((s, r) => s + r.cents, 0)
}

/** Money in → household → categories (→ subcategories when `deep`), plus Kept or Shortfall. */
export function inOutGraph(flow: Flow, index: CategoryIndex, deep: boolean): Graph {
  const nodes: NodeIn[] = []
  const links: LinkIn[] = []
  const hub: NodeIn = { id: HUB, label: 'Household', layer: 1, color: 'var(--flow-root)' }
  nodes.push(hub)

  const merged = new Map<string, number>()
  for (const s of flow.income) merged.set(s.name, (merged.get(s.name) ?? 0) + s.cents)
  for (const [name, cents] of merged) {
    const id = `in:${name}`
    nodes.push({ id, label: name, layer: 0, color: 'var(--positive)' })
    links.push({ source: id, target: HUB, value: cents })
  }

  const top = rowsFor(flow, index)
  const spent = top.reduce((s, r) => s + Math.max(0, r.cents), 0)
  const income = [...merged.values()].reduce((s, v) => s + Math.max(0, v), 0)

  for (const r of top) {
    nodes.push({ id: `c:${r.id}`, label: r.name, layer: 2, color: r.color, drill: r.id })
    links.push({ source: HUB, target: `c:${r.id}`, value: r.cents })
    if (deep && r.id !== UNCATEGORISED && r.cents > 0) {
      for (const s of rowsFor(flow, index, r.id)) {
        nodes.push({
          id: `s:${r.id}:${s.id}`,
          label: s.name,
          layer: 3,
          color: r.color,
          drill: s.id,
        })
        links.push({ source: `c:${r.id}`, target: `s:${r.id}:${s.id}`, value: s.cents })
      }
    }
  }
  if (income > spent) {
    nodes.push({ id: KEPT, label: 'Kept', layer: 2, color: 'var(--brand)' })
    links.push({ source: HUB, target: KEPT, value: income - spent })
  } else if (spent > income) {
    nodes.push({ id: SHORT, label: 'Beyond income', layer: 0, color: 'var(--warn)' })
    links.push({ source: SHORT, target: HUB, value: spent - income })
  }
  return { nodes, links, inCents: Math.max(income, spent), outCents: spent }
}

/** Accounts → top-level categories. */
export function accountGraph(
  flow: Flow,
  index: CategoryIndex,
  accountName: (id: string) => string,
): Graph {
  const nodes = new Map<string, NodeIn>()
  const links: LinkIn[] = []
  for (const a of flow.accounts) {
    const an = `a:${a.accountId}`
    const root = a.topCategoryId ? (index.root(a.topCategoryId)?.id ?? a.topCategoryId) : undefined
    const id = cid(root)
    const cn = `c:${id}`
    if (!nodes.has(an))
      nodes.set(an, {
        id: an,
        label: accountName(a.accountId),
        layer: 0,
        color: 'var(--flow-root)',
      })
    if (!nodes.has(cn))
      nodes.set(cn, {
        id: cn,
        label: root ? (index.byId.get(root)?.name ?? 'Other') : 'Uncategorised',
        layer: 1,
        color: root ? index.color(root) : colorVar(0),
        drill: id,
      })
    links.push({ source: an, target: cn, value: a.cents })
  }
  const spent = flow.accounts.reduce((s, a) => s + Math.max(0, a.cents), 0)
  return { nodes: [...nodes.values()], links, inCents: spent, outCents: spent }
}

/** Everything under one category: it on the left, its subcategories on the right. */
export function focusGraph(flow: Flow, index: CategoryIndex, focus: string): Graph {
  const cat = index.byId.get(focus)
  const root: NodeIn = {
    id: 'focus',
    label: cat?.name ?? 'Category',
    layer: 0,
    color: index.color(focus),
  }
  const nodes: NodeIn[] = [root]
  const links: LinkIn[] = []
  for (const r of rowsFor(flow, index, focus)) {
    nodes.push({
      id: `s:${r.id}`,
      label: r.name,
      layer: 1,
      color: r.color,
      drill: r.hasChildren ? r.id : r.id === focus ? undefined : r.id,
    })
    links.push({ source: 'focus', target: `s:${r.id}`, value: r.cents })
  }
  const total = spentUnder(flow, index, focus)
  return { nodes, links, inCents: total, outCents: total }
}
