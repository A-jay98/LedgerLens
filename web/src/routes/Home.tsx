import { EmptyState, PageHeader } from '../components/EmptyState'

export function Home() {
  return (
    <>
      <PageHeader title="Home" />
      <EmptyState icon="upload" title="Nothing here yet">
        Upload your first statement and your month will show up here: pace, what came in, what went
        out and what you kept.
      </EmptyState>
    </>
  )
}
