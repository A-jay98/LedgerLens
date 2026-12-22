import { EmptyState, PageHeader } from '../components/EmptyState'

export function Statements() {
  return (
    <>
      <PageHeader title="Statements" />
      <EmptyState icon="upload" title="No statements uploaded">
        Each statement is checked to the cent before anything is imported.
      </EmptyState>
    </>
  )
}
