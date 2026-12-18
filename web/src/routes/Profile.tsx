import { PageHeader } from '../components/EmptyState'
import { useMe } from '../session'
import { type ThemePref, useTheme } from '../theme'

const OPTIONS: { value: ThemePref; label: string }[] = [
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
  { value: 'system', label: 'System' },
]

export function Profile() {
  const { data: me, isPending, isError } = useMe()
  const { pref, setPref } = useTheme()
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
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-sm">
            <dt className="text-ink-muted">Name</dt>
            <dd>{me.displayName}</dd>
            <dt className="text-ink-muted">Email</dt>
            <dd>{me.email}</dd>
          </dl>
        )}
      </section>
      <section className="rounded-lg border border-border bg-surface p-5">
        <h2 className="mb-3 text-[17px] font-semibold">Theme</h2>
        <fieldset className="m-0 inline-flex min-w-0 rounded-md border border-border-strong p-0.5">
          <legend className="sr-only">Theme</legend>
          {OPTIONS.map((o) => (
            <button
              key={o.value}
              type="button"
              aria-pressed={pref === o.value}
              onClick={() => setPref(o.value)}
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
