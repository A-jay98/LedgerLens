import { useCategoryIndex } from '../../api/hooks/categories'

/** Spending categories as a flat, sorted list of "Parent › Child" paths, for a select. */
export function useCategoryOptions() {
  const { index } = useCategoryIndex()
  return [...index.byId.values()]
    .filter((c) => !c.archived && c.kind === 'spend')
    .map((c) => ({ id: c.id, path: index.path(c.id) }))
    .sort((a, b) => a.path.localeCompare(b.path))
}
