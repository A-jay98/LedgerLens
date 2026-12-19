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

export function Trends() {
  return (
    <>
      <PageHeader title="Trends" />
      <EmptyState icon="trend" title="No trends yet">
        Trends need at least two months of statements.
      </EmptyState>
    </>
  )
}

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

export function Goals() {
  return (
    <>
      <PageHeader title="Goals" />
      <EmptyState icon="trophy" title="No goals set">
        Set a share of income to keep, or a cap for a category.
      </EmptyState>
    </>
  )
}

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

export function Review() {
  return (
    <>
      <PageHeader title="Review" />
      <EmptyState icon="inbox" title="Nothing to review">
        Transactions that need a category or a second look will wait here.
      </EmptyState>
    </>
  )
}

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
