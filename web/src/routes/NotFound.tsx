import { EmptyState, PageHeader } from '../components/EmptyState'

export function NotFound() {
  return (
    <>
      <PageHeader title="Page not found" />
      <EmptyState icon="alert" title="No such page">
        Check the address, or use the navigation.
      </EmptyState>
    </>
  )
}
