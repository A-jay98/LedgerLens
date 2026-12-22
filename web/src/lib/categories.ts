import type { components } from '../api/schema'

export type Category = components['schemas']['Category']

export type CategoryNode = { category: Category; children: CategoryNode[] }

const bySort = (a: Category, b: Category) => a.sort - b.sort || a.name.localeCompare(b.name)

/** The flat list the API returns, as a tree (two levels in practice, any depth works). */
export function buildTree(cats: Category[], opts: { archived?: boolean } = {}): CategoryNode[] {
  const list = cats.filter((c) => opts.archived || !c.archived).sort(bySort)
  const nodes = new Map<string, CategoryNode>(
    list.map((c) => [c.id, { category: c, children: [] }]),
  )
  const roots: CategoryNode[] = []
  for (const c of list) {
    const node = nodes.get(c.id) as CategoryNode
    const parent = c.parentId ? nodes.get(c.parentId) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  return roots
}

/** Lookups over the flat list. Cheap to build; make one per render with useMemo. */
export function categoryIndex(cats: Category[]) {
  const byId = new Map(cats.map((c) => [c.id, c]))
  const tree = buildTree(cats)
  const childrenOf = (id: string) => cats.filter((c) => c.parentId === id).sort(bySort)

  const root = (id: string): Category | undefined => {
    let cur = byId.get(id)
    for (let hops = 0; cur?.parentId && hops < 10; hops++) cur = byId.get(cur.parentId) ?? cur
    return cur
  }

  /** "Food › Groceries" */
  const path = (id?: string): string => {
    const parts: string[] = []
    let cur = id ? byId.get(id) : undefined
    for (let hops = 0; cur && hops < 10; hops++) {
      parts.unshift(cur.name)
      cur = cur.parentId ? byId.get(cur.parentId) : undefined
    }
    return parts.join(' › ')
  }

  /** CSS variable for the colour; children use their top-level category's. */
  const color = (id?: string): string => colorVar(id ? root(id)?.colorSlot : 0)

  /**
   * Sums amounts per category and rolls each child's total into its parent.
   * `own` is keyed by category id (uncategorised amounts have no key and are ignored).
   */
  const rollUp = (own: ReadonlyMap<string, number>): Map<string, number> => {
    const out = new Map<string, number>()
    const walk = (n: CategoryNode): number => {
      const total = n.children.reduce((s, ch) => s + walk(ch), own.get(n.category.id) ?? 0)
      out.set(n.category.id, total)
      return total
    }
    for (const r of buildTree(cats, { archived: true })) walk(r)
    return out
  }

  return { byId, tree, childrenOf, root, path, color, rollUp }
}

export type CategoryIndex = ReturnType<typeof categoryIndex>

/** Slots 1-8 are cat-1..8, anything else is the neutral "other". */
export function colorVar(slot?: number): string {
  return slot && slot >= 1 && slot <= 8 ? `var(--cat-${slot})` : 'var(--cat-other)'
}
