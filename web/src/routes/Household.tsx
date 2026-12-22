import { EmptyState, PageHeader } from '../components/EmptyState'

export function Household() {
  return (
    <>
      <PageHeader title="Household" />
      <EmptyState icon="users" title="Set up your household">
        People, accounts and categories live here.
      </EmptyState>
    </>
  )
}
