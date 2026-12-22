import { EmptyState, PageHeader } from '../components/EmptyState'

export function Trends() {
  return (
    <>
      <PageHeader title="Trends" />
      <EmptyState icon="trend" title="No trends yet">
        Trends need at least two months of statements.
      </EmptyState>
    </>
  )
}
