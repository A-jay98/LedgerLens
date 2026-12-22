import { useState } from 'react'
import { EmptyState, PageHeader } from '../components/EmptyState'
import { type Me, useCreateHousehold, useLogout } from '../session'

/** Shown instead of the app until the user belongs to a household. */
export function Onboarding({ me }: { me: Me }) {
  const create = useCreateHousehold()
  const logout = useLogout()
  const [name, setName] = useState('')

  if (me.onboarding === 'create_household')
    return (
      <>
        <PageHeader title="Set up your household" />
        <form
          className="max-w-md rounded-lg border border-border bg-surface p-5"
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim()) create.mutate(name.trim())
          }}
        >
          <label htmlFor="household-name" className="mb-1 block text-sm font-medium">
            Household name
          </label>
          <input
            id="household-name"
            value={name}
            maxLength={80}
            onChange={(e) => setName(e.target.value)}
            className="h-10 w-full rounded-md border border-border-strong bg-bg px-3"
          />
          <p className="mt-2 text-sm text-ink-muted">
            You become its owner. Your partner joins once they have signed in and you add them.
          </p>
          {create.isError && (
            <p role="alert" className="mt-2 text-sm text-danger">
              Could not create the household. Try again.
            </p>
          )}
          <button
            type="submit"
            disabled={!name.trim() || create.isPending}
            className="mt-4 h-10 rounded-md bg-brand px-4 font-medium text-on-brand disabled:opacity-50"
          >
            Create household
          </button>
        </form>
      </>
    )

  return (
    <EmptyState icon="user" title="Waiting for an admin">
      You are signed in as {me.displayName}. An admin needs to add you to the household.{' '}
      <button type="button" onClick={() => logout.mutate()} className="underline">
        Sign out
      </button>
    </EmptyState>
  )
}
