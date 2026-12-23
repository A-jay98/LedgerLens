import { useState } from 'react'
import { PageHeader } from '../components/EmptyState'
import { useLogout, useMe, useUpdateMe } from '../session'
import { type ThemePref, useTheme } from '../theme'
import { ConnectClaude } from './profile/ConnectClaude'

const OPTIONS: { value: ThemePref; label: string }[] = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' },
]

export function Profile() {
  const { data: me, isPending, isError } = useMe()
  const { pref, setPref } = useTheme()
  const update = useUpdateMe()
  const logout = useLogout()
  const [name, setName] = useState<string | null>(null)
  return (
    <>
      <PageHeader title="Profile" />
      <section className="mb-6 rounded-lg border border-border bg-surface p-5">
        <h2 className="mb-3 text-[17px] font-semibold">Account</h2>
        {isPending && <p className="text-sm text-ink-muted">Loading…</p>}
        {isError && (
          <p className="text-sm text-ink-muted">Account details are not available yet.</p>
        )}
        {me && (
          <>
            <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-2 text-sm">
              <dt className="text-ink-muted">Name</dt>
              <dd>
                <form
                  className="flex gap-2"
                  onSubmit={(e) => {
                    e.preventDefault()
                    const next = (name ?? me.displayName).trim()
                    if (next && next !== me.displayName)
                      update.mutate({ displayName: next }, { onSuccess: () => setName(null) })
                  }}
                >
                  <input
                    aria-label="Display name"
                    value={name ?? me.displayName}
                    maxLength={80}
                    onChange={(e) => setName(e.target.value)}
                    className="h-9 min-w-0 flex-1 rounded-md border border-border-strong bg-bg px-3"
                  />
                  <button
                    type="submit"
                    disabled={update.isPending || name === null || name.trim() === me.displayName}
                    className="h-9 rounded-md border border-border-strong px-3 font-medium disabled:opacity-50"
                  >
                    Save
                  </button>
                </form>
              </dd>
              <dt className="text-ink-muted">Email</dt>
              <dd>{me.email}</dd>
              {me.household && (
                <>
                  <dt className="text-ink-muted">Household</dt>
                  <dd>{me.household.name}</dd>
                </>
              )}
            </dl>
            <button
              type="button"
              onClick={() => logout.mutate()}
              className="mt-4 h-9 rounded-md border border-border-strong px-3 font-medium"
            >
              Sign out
            </button>
          </>
        )}
      </section>
      {me?.household && <ConnectClaude />}
      <section className="rounded-lg border border-border bg-surface p-5">
        <h2 className="mb-3 text-[17px] font-semibold">Theme</h2>
        <fieldset className="m-0 inline-flex min-w-0 rounded-md border border-border-strong p-0.5">
          <legend className="sr-only">Theme</legend>
          {OPTIONS.map((o) => (
            <button
              key={o.value}
              type="button"
              aria-pressed={pref === o.value}
              onClick={() => {
                setPref(o.value)
                if (me) update.mutate({ theme: o.value })
              }}
              className={`h-9 rounded-sm px-4 text-sm font-medium ${
                pref === o.value ? 'bg-brand text-on-brand' : 'text-ink-muted hover:text-ink'
              }`}
            >
              {o.label}
            </button>
          ))}
        </fieldset>
      </section>
    </>
  )
}
