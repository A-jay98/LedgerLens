import { EmptyState, PageHeader } from '../../components/EmptyState'

export function Telemetry() {
  return (
    <>
      <PageHeader title="Telemetry" />
      <EmptyState icon="trend" title="No data yet">
        Usage and cost of outside services will appear here.
      </EmptyState>
    </>
  )
}
