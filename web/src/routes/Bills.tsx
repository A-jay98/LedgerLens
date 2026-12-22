import { EmptyState, PageHeader } from '../components/EmptyState'

export function Bills() {
  return (
    <>
      <PageHeader title="Bills" />
      <EmptyState icon="receipt" title="No bills detected">
        Repeating charges and subscriptions appear after a few months of statements.
      </EmptyState>
    </>
  )
}
