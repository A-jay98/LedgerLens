import { EmptyState, PageHeader } from '../components/EmptyState'

export function Flow() {
  return (
    <>
      <PageHeader title="Flow" />
      <EmptyState icon="flow" title="No flow yet">
        Once statements are in, this follows money from income through the household to categories.
      </EmptyState>
    </>
  )
}
