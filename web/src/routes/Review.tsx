import { EmptyState, PageHeader } from '../components/EmptyState'

export function Review() {
  return (
    <>
      <PageHeader title="Review" />
      <EmptyState icon="inbox" title="Nothing to review">
        Transactions that need a category or a second look will wait here.
      </EmptyState>
    </>
  )
}
