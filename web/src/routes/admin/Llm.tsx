import { EmptyState, PageHeader } from '../../components/EmptyState'

export function Llm() {
  return (
    <>
      <PageHeader title="LLM" />
      <EmptyState icon="cog" title="Not set up">
        Categorisation of new merchants by a language model will be managed here.
      </EmptyState>
    </>
  )
}
