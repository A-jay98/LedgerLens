import { EmptyState, PageHeader } from '../components/EmptyState'

export function StatementImport() {
  return (
    <>
      <PageHeader title="Statement" />
      <EmptyState icon="upload" title="Nothing to show">
        Details of one imported statement will appear here.
      </EmptyState>
    </>
  )
}
