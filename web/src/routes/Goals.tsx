import { EmptyState, PageHeader } from '../components/EmptyState'

export function Goals() {
  return (
    <>
      <PageHeader title="Goals" />
      <EmptyState icon="trophy" title="No goals set">
        Set a share of income to keep, or a cap for a category.
      </EmptyState>
    </>
  )
}
