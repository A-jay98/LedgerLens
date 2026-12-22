import { EmptyState, PageHeader } from '../components/EmptyState'

export function Transactions() {
  return (
    <>
      <PageHeader title="Transactions" />
      <EmptyState icon="list" title="No transactions yet">
        Every transaction from your imported statements will be listed here.
      </EmptyState>
    </>
  )
}
