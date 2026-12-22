import { useMemo, useState } from 'react'
import { type Account, useAccounts } from '../../api/hooks/accounts'
import { type ImportDetail, useResolveImport } from '../../api/hooks/imports'
import { btnPrimary, ErrorLine, input } from '../../components/ui'
import { shortDate } from '../../lib/dates'
import { accountLabel } from './AccountStatus'
import {
  assign,
  buildProfile,
  centsText,
  LAYOUTS,
  layoutsFor,
  ROLE_LABEL,
  ROLES,
  type Role,
  readDate,
  readRow,
  rolesFromProfile,
} from './csvMapping'

const field = 'h-11 w-full sm:h-9'

/** "day first" for DD/MM/YYYY: the one thing that tells two readings of 03/04/2026 apart. */
const orderHint = (label: string) =>
  label.startsWith('DD') ? 'day first' : label.startsWith('MM') ? 'month first' : 'year first'

/**
 * Maps a CSV's columns, once per account (T16). Shown while a CSV waits in
 * `needs_input/unknown_layout`, and under "Change the column mapping" when a read one does not
 * balance. Every column is listed with examples from the file and answers one question,
 * "what is in this column?", so it works one thumb at a time. Pre-filled from the server's guess
 * or the account's saved mapping; submitting saves it on the account and reads the file again.
 */
export function CsvMapping({ detail }: { detail: ImportDetail }) {
  const accounts = useAccounts()
  // The saved mapping seeds the form's state, so wait until the accounts are known.
  if (accounts.isPending) return <p className="text-sm text-ink-muted">Loading…</p>
  return <MappingForm detail={detail} accounts={accounts.data ?? []} />
}

function MappingForm({ detail, accounts }: { detail: ImportDetail; accounts: Account[] }) {
  const imp = detail.import
  const pv = detail.csv
  const resolve = useResolveImport()
  const account = accounts.find((a) => a.id === imp.accountId)
  const start = account?.csvProfile ?? pv?.guess
  const columns = pv?.columns ?? 0

  const [roles, setRoles] = useState<Role[]>(() => (start ? rolesFromProfile(start, columns) : []))
  const [hasHeader, setHasHeader] = useState(start?.hasHeader ?? true)
  const [dateFormat, setDateFormat] = useState(start?.dateFormat ?? '')
  const [spendPositive, setSpendPositive] = useState(start?.invertAmount ?? false)
  const [pick, setPick] = useState('')
  const accountId = imp.accountId ?? pick

  const rows = pv?.rows ?? []
  const body = hasHeader ? rows.slice(1) : rows
  const dateCol = roles.indexOf('date')
  const samples = useMemo(
    () => (dateCol < 0 ? [] : body.map((r) => r[dateCol] ?? '')),
    [body, dateCol],
  )
  // The server read more rows than the preview shows; trust it while the date column is its guess.
  const candidates = useMemo(
    () =>
      pv && dateCol === pv.guess.dateColumn && pv.dateFormats.length > 0
        ? pv.dateFormats
        : layoutsFor(samples),
    [pv, dateCol, samples],
  )

  if (!pv || columns === 0)
    return (
      <p className="text-sm text-ink-muted">
        This file could not be shown as a table. Export OFX or QFX from your bank if it offers one.
      </p>
    )

  const built = buildProfile({ roles, hasHeader, dateFormat, spendPositive })
  const needAccount = !imp.accountId && !pick
  const profile = built.profile
  const readable = profile ? body.map((r, n) => ({ key: `row-${n}`, ...readRow(profile, r) })) : []
  const colList = Array.from({ length: columns }, (_, i) => ({ key: `col-${i}`, i }))
  const unreadable = readable.some((r) => r.date === undefined || r.cents === undefined)
  const ready = !!built.profile && !needAccount && !unreadable
  const hasAmount = roles.includes('amount')
  const titleOf = (i: number) => (hasHeader && rows[0]?.[i]) || `Column ${i + 1}`

  // The sample that tells candidate readings apart, so the question shows a real date.
  const demo =
    samples.find((s) => new Set(candidates.map((c) => readDate(c, s))).size > 1) ??
    samples.find((s) => s.trim() !== '') ??
    ''
  const layout = (go: string) => LAYOUTS.find((l) => l.go === go)

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (!ready || !built.profile) return
        resolve.mutate({
          id: imp.id,
          csvProfile: built.profile,
          ...(imp.accountId ? {} : { accountId }),
        })
      }}
    >
      <div>
        <h2 className="font-serif text-xl font-semibold">Map the columns</h2>
        <p className="mt-1 text-sm text-ink-muted">
          Say what each column holds. It is saved on the account, so next month&apos;s CSV imports
          without asking.
        </p>
      </div>

      {pv.preset && (
        <p className="rounded-md border border-warn/40 bg-warn-soft p-3 text-sm">
          <strong>Check these.</strong> The columns were filled in from a layout that is reported
          for files like this ({pv.preset}), not one we have confirmed. Look at each column and at
          the check below before saving.
        </p>
      )}

      {imp.accountId ? (
        <p className="text-sm">
          For <strong>{accountLabel(account)}</strong>
        </p>
      ) : (
        <label className="flex flex-col gap-1 text-sm">
          <span className="font-medium">Which account is this file from?</span>
          <select
            className={`${input} ${field}`}
            value={pick}
            onChange={(e) => setPick(e.target.value)}
          >
            <option value="">Choose an account…</option>
            {accounts
              .filter((a) => !a.archived)
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                  {a.last4 ? ` ··${a.last4}` : ''}
                </option>
              ))}
          </select>
        </label>
      )}

      <label className="flex min-h-11 items-center gap-3 text-sm sm:min-h-0">
        <input
          type="checkbox"
          className="size-5"
          checked={hasHeader}
          onChange={(e) => setHasHeader(e.target.checked)}
        />
        The first row is a header (column names), not a transaction
      </label>

      <fieldset className="flex flex-col gap-3">
        <legend className="mb-1 text-sm font-medium">What is in each column?</legend>
        {colList.map(({ key, i }) => {
          const examples = body
            .map((r) => r[i] ?? '')
            .filter(Boolean)
            .slice(0, 3)
          return (
            <div
              key={key}
              className="grid gap-2 rounded-lg border border-border bg-bg p-3 sm:grid-cols-[1fr_16rem] sm:items-center"
            >
              <div className="min-w-0">
                <div className="text-sm font-semibold">{titleOf(i)}</div>
                <div className="truncate text-sm text-ink-muted" title={examples.join(' · ')}>
                  {examples.length > 0 ? examples.join(' · ') : 'empty in the first rows'}
                </div>
              </div>
              <select
                aria-label={`${titleOf(i)} holds`}
                className={`${input} ${field}`}
                value={roles[i] ?? 'ignore'}
                onChange={(e) => setRoles(assign(roles, i, e.target.value as Role))}
              >
                {ROLES.map((r) => (
                  <option key={r} value={r}>
                    {ROLE_LABEL[r]}
                  </option>
                ))}
              </select>
            </div>
          )
        })}
      </fieldset>

      {dateCol >= 0 && (
        <fieldset className="flex flex-col gap-2">
          <legend className="text-sm font-medium">
            {candidates.length > 1
              ? `Dates like ${demo} can be read two ways. Which is it?`
              : 'How are the dates written?'}
          </legend>
          {candidates.length === 0 ? (
            <>
              <p className="text-sm text-danger">
                None of the usual formats reads every date in this column. Check that it is the date
                column, or pick the closest format.
              </p>
              <select
                aria-label="Date format"
                className={`${input} ${field}`}
                value={dateFormat}
                onChange={(e) => setDateFormat(e.target.value)}
              >
                <option value="">Choose a format…</option>
                {LAYOUTS.map((l) => (
                  <option key={l.go} value={l.go}>
                    {l.label}
                  </option>
                ))}
              </select>
            </>
          ) : (
            candidates.map((go) => {
              const l = layout(go)
              const iso = readDate(go, demo)
              return (
                <label
                  key={go}
                  className="flex min-h-11 items-center gap-3 rounded-md border border-border bg-bg px-3 text-sm sm:min-h-9"
                >
                  <input
                    type="radio"
                    name="date-format"
                    className="size-4"
                    checked={dateFormat === go}
                    onChange={() => setDateFormat(go)}
                  />
                  <span>
                    {iso ? shortDate(iso, '1900-01-01') : demo}
                    {l && (
                      <span className="text-ink-muted">
                        {' '}
                        · {orderHint(l.label)} ({l.label})
                      </span>
                    )}
                  </span>
                </label>
              )
            })
          )}
        </fieldset>
      )}

      {hasAmount && (
        <fieldset className="flex flex-col gap-2">
          <legend className="text-sm font-medium">How does this file show money you spent?</legend>
          {[
            [false, 'As a negative number', '\u221212.30, and money in is positive'],
            [true, 'As a positive number', '12.30, and money in is negative'],
          ].map(([v, label, hint]) => (
            <label
              key={String(v)}
              className="flex min-h-11 items-center gap-3 rounded-md border border-border bg-bg px-3 text-sm sm:min-h-9"
            >
              <input
                type="radio"
                name="sign"
                className="size-4"
                checked={spendPositive === v}
                onChange={() => setSpendPositive(v as boolean)}
              />
              <span>
                {label as string} <span className="text-ink-muted">({hint as string})</span>
              </span>
            </label>
          ))}
        </fieldset>
      )}

      {built.profile && (
        <section aria-labelledby="csv-check" className="flex flex-col gap-2">
          <h3 id="csv-check" className="text-sm font-medium">
            Check: how the first rows will be read
          </h3>
          <div className="overflow-x-auto rounded-lg border border-border bg-bg">
            <table className="w-full text-left text-sm">
              <tbody className="divide-y divide-border">
                {readable.slice(0, 5).map((r) => (
                  <tr key={r.key}>
                    <td className="whitespace-nowrap px-2 py-2 sm:px-3">
                      {r.date ? (
                        shortDate(r.date, '1900-01-01')
                      ) : (
                        <span className="text-danger">?</span>
                      )}
                    </td>
                    <td className="max-w-[6rem] truncate px-2 py-2 sm:max-w-none sm:px-3">
                      {r.description || <span className="text-ink-muted">(none)</span>}
                    </td>
                    <td className="whitespace-nowrap px-2 py-2 text-right tabular-nums sm:px-3">
                      {r.cents === undefined ? (
                        <span className="text-danger">?</span>
                      ) : (
                        centsText(r.cents)
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {unreadable && (
            <p role="alert" className="text-sm text-danger">
              A ? means that cell does not read with these choices. Change the column or format
              above.
            </p>
          )}
        </section>
      )}

      {built.missing.length > 0 && (
        <p className="text-sm text-ink-muted">Still needed: {built.missing.join('; ')}.</p>
      )}
      {needAccount && <p className="text-sm text-ink-muted">Choose the account above.</p>}
      <div>
        <button
          type="submit"
          className={`${btnPrimary} h-11 w-full sm:h-9 sm:w-auto`}
          disabled={!ready || resolve.isPending}
        >
          Save mapping and read the file
        </button>
      </div>
      <ErrorLine error={resolve.error} />
    </form>
  )
}
