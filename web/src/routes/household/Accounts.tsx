import { useState } from 'react'
import { Link } from 'react-router'
import {
  type Account,
  useAccounts,
  useArchiveAccount,
  useCreateAccount,
  useUpdateAccount,
} from '../../api/hooks/accounts'
import { usePersons } from '../../api/hooks/household'
import { Amount } from '../../components/Amount'
import { Banner } from '../../components/Banner'
import { Chip } from '../../components/Chip'
import { EmptyState } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { PersonAvatar } from '../../components/PersonAvatar'
import { Segmented } from '../../components/Segmented'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, card, ErrorLine, Loading } from '../../components/ui'
import { confirmBtn, control, Field, Select } from './fields'

export const KIND_LABEL = {
  credit: 'Credit card',
  chequing: 'Chequing',
  savings: 'Savings',
} as const
const ROLE_LABEL = {
  primary: 'Primary',
  joint: 'Joint owner',
  authorized: 'Authorized user',
} as const

type Holder = Account['holders'][number]
type Editing = { account?: Account } | null

export function Accounts() {
  const accounts = useAccounts()
  const persons = usePersons()
  const [editing, setEditing] = useState<Editing>(null)
  const live = accounts.data?.filter((a) => !a.archived) ?? []
  const archived = accounts.data?.filter((a) => a.archived) ?? []
  const personName = (id: string) => persons.data?.find((p) => p.id === id)?.displayName ?? '?'

  return (
    <section className="flex flex-col gap-4">
      <Loading query={accounts} />
      {accounts.data && live.length === 0 && (
        <EmptyState icon="wallet" title="Add your first account, then upload a statement">
          An account is a card or bank account whose statements you will upload. Add it here first
          so each statement lands in the right place.
        </EmptyState>
      )}
      {live.length > 0 && (
        <>
          <div className="flex justify-end">
            <button type="button" className={btnPrimary} onClick={() => setEditing({})}>
              <Icon name="plus" className="mr-1 inline size-4" />
              Add account
            </button>
          </div>
          <ul className="grid gap-3 md:grid-cols-2">
            {live.map((a) => (
              <li key={a.id} className={`${card} flex flex-col gap-3`}>
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <h2 className="truncate text-[17px] font-semibold">{a.name}</h2>
                    <p className="truncate text-sm text-ink-muted">
                      {[a.institution, a.last4 && `•${a.last4}`].filter(Boolean).join(' ')}
                    </p>
                  </div>
                  <Chip icon={a.kind === 'credit' ? 'receipt' : 'wallet'}>
                    {KIND_LABEL[a.kind]}
                  </Chip>
                </div>
                <p className="text-sm text-ink-muted">
                  {a.balanceCents === undefined ? (
                    'No statement imported yet'
                  ) : (
                    <>
                      {a.kind === 'credit' ? 'Owed ' : 'Balance '}
                      <Amount
                        cents={a.kind === 'credit' ? Math.abs(a.balanceCents) : a.balanceCents}
                        sign="signed"
                        className="font-semibold text-ink"
                      />
                      {a.balanceOn && ` on ${a.balanceOn}`}
                    </>
                  )}
                </p>
                <ul className="flex flex-col gap-1.5">
                  {a.holders.map((h) => (
                    <li key={h.personId} className="flex items-center gap-2 text-sm">
                      <PersonAvatar personId={h.personId} joint={h.role === 'joint'} />
                      <span className="truncate">{personName(h.personId)}</span>
                      <span className="text-ink-muted">
                        {ROLE_LABEL[h.role]}
                        {h.cardLast4 && ` · card •${h.cardLast4}`}
                      </span>
                    </li>
                  ))}
                </ul>
                <div className="flex gap-2">
                  <button
                    type="button"
                    className={btn}
                    aria-label={`Edit ${a.name}`}
                    onClick={() => setEditing({ account: a })}
                  >
                    Edit
                  </button>
                  <Link to="/statements" className={`${btn} inline-flex items-center`}>
                    Upload statement
                  </Link>
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
      {accounts.data && live.length === 0 && (
        <div className="flex justify-center">
          <button type="button" className={btnPrimary} onClick={() => setEditing({})}>
            <Icon name="plus" className="mr-1 inline size-4" />
            Add account
          </button>
        </div>
      )}
      {archived.length > 0 && (
        <details className="text-sm">
          <summary className="cursor-pointer text-ink-muted">Archived ({archived.length})</summary>
          <ul className="mt-2 flex flex-col gap-1 text-ink-muted">
            {archived.map((a) => (
              <li key={a.id}>{a.name}</li>
            ))}
          </ul>
        </details>
      )}
      <Sheet
        open={!!editing}
        onClose={() => setEditing(null)}
        title={editing?.account ? 'Edit account' : 'Add account'}
      >
        {editing && (
          <AccountForm
            key={editing.account?.id ?? 'new'}
            account={editing.account}
            onDone={() => setEditing(null)}
          />
        )}
      </Sheet>
    </section>
  )
}

const blank = (personId: string): Holder => ({ personId, role: 'primary' })

export function AccountForm({ account, onDone }: { account?: Account; onDone: () => void }) {
  const persons = usePersons()
  const create = useCreateAccount()
  const update = useUpdateAccount()
  const archive = useArchiveAccount()
  const [name, setName] = useState(account?.name ?? '')
  const [institution, setInstitution] = useState(account?.institution ?? '')
  const [kind, setKind] = useState<Account['kind']>(account?.kind ?? 'chequing')
  const [last4, setLast4] = useState(account?.last4 ?? '')
  const [cycleDay, setCycleDay] = useState(account?.cycleDay ? String(account.cycleDay) : '')
  const [holders, setHolders] = useState<Holder[]>(account?.holders ?? [])
  const [defaultShared, setDefaultShared] = useState(account?.defaultShared ?? false)
  const [confirmArchive, setConfirmArchive] = useState(false)

  const people = persons.data ?? []
  // The first person is the obvious holder of a new account.
  const rows: Holder[] = holders.length > 0 ? holders : people[0] ? [blank(people[0].id)] : []
  const setRow = (i: number, patch: Partial<Holder>) =>
    setHolders(rows.map((h, j) => (j === i ? { ...h, ...patch } : h)))

  const primaries = rows.filter((h) => h.role === 'primary').length
  const dupes = new Set(rows.map((h) => h.personId)).size !== rows.length
  const day = cycleDay === '' ? undefined : Number(cycleDay)
  const problem = !name.trim()
    ? 'Give the account a name.'
    : !/^([0-9]{4})?$/.test(last4)
      ? 'Last 4 digits must be exactly four digits.'
      : day !== undefined && !(Number.isInteger(day) && day >= 1 && day <= 31)
        ? 'Statement day must be 1 to 31.'
        : rows.length === 0
          ? 'Add at least one person first.'
          : primaries !== 1
            ? 'Choose exactly one primary holder.'
            : dupes
              ? 'Each person can appear once.'
              : rows.some((h) => !/^([0-9]{4})?$/.test(h.cardLast4 ?? ''))
                ? 'Card last 4 must be four digits.'
                : ''

  const m = account ? update : create
  const submit = () => {
    if (problem) return
    const body = {
      name: name.trim(),
      institution: institution.trim(),
      kind,
      last4,
      defaultShared,
      ...(day !== undefined && { cycleDay: day }),
      ...(account?.csvProfile && { csvProfile: account.csvProfile }),
      holders: rows.map((h) => ({
        personId: h.personId,
        role: h.role,
        ...(h.cardLast4 && { cardLast4: h.cardLast4 }),
        ...(h.statementName?.trim() && { statementName: h.statementName.trim() }),
      })),
    }
    if (account) update.mutate({ id: account.id, ...body }, { onSuccess: onDone })
    else create.mutate(body, { onSuccess: onDone })
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <Field label="Name">
        {(id) => (
          <input
            id={id}
            className={control}
            value={name}
            maxLength={80}
            placeholder="Everyday chequing"
            onChange={(e) => setName(e.target.value)}
          />
        )}
      </Field>
      <div className="flex flex-col gap-1">
        <span className="text-xs font-semibold uppercase tracking-wide text-ink-muted">Type</span>
        <Segmented<Account['kind']>
          label="Account type"
          value={kind}
          onChange={setKind}
          options={[
            { value: 'chequing', label: 'Chequing' },
            { value: 'savings', label: 'Savings' },
            { value: 'credit', label: 'Credit card' },
          ]}
        />
      </div>
      <div className="grid grid-cols-2 gap-3">
        <Field label="Institution">
          {(id) => (
            <input
              id={id}
              className={control}
              value={institution}
              maxLength={80}
              onChange={(e) => setInstitution(e.target.value)}
            />
          )}
        </Field>
        <Field label="Last 4 digits" hint="Helps match statements.">
          {(id) => (
            <input
              id={id}
              className={control}
              inputMode="numeric"
              value={last4}
              maxLength={4}
              onChange={(e) => setLast4(e.target.value)}
            />
          )}
        </Field>
      </div>
      <Field label="Statement ends on day" hint="Optional. Leave blank to learn it from imports.">
        {(id) => (
          <input
            id={id}
            className={`${control} max-w-24`}
            inputMode="numeric"
            value={cycleDay}
            maxLength={2}
            onChange={(e) => setCycleDay(e.target.value)}
          />
        )}
      </Field>

      <fieldset className="m-0 flex min-w-0 flex-col gap-3 border-0 p-0">
        <legend className="mb-1 text-xs font-semibold uppercase tracking-wide text-ink-muted">
          Holders
        </legend>
        {rows.map((h, i) => (
          <div
            // biome-ignore lint/suspicious/noArrayIndexKey: rows are positional and the person can change, so it cannot be the key
            key={`holder-${i}`}
            className="flex flex-col gap-2 rounded-md border border-border p-3"
          >
            <div className="grid grid-cols-2 gap-2">
              <Field label="Person">
                {(id) => (
                  <Select
                    id={id}
                    value={h.personId}
                    onChange={(v) => setRow(i, { personId: v })}
                    options={people
                      .filter((p) => p.id === h.personId || !rows.some((o) => o.personId === p.id))
                      .map((p) => ({ value: p.id, label: p.displayName }))}
                  />
                )}
              </Field>
              <Field label="Role">
                {(id) => (
                  <Select
                    id={id}
                    value={h.role}
                    onChange={(v) => setRow(i, { role: v as Holder['role'] })}
                    options={Object.entries(ROLE_LABEL).map(([value, label]) => ({ value, label }))}
                  />
                )}
              </Field>
              <Field label="Name on statement">
                {(id) => (
                  <input
                    id={id}
                    className={control}
                    value={h.statementName ?? ''}
                    maxLength={80}
                    placeholder="CARDMEMBER ONE"
                    onChange={(e) => setRow(i, { statementName: e.target.value })}
                  />
                )}
              </Field>
              <Field label="Card last 4">
                {(id) => (
                  <input
                    id={id}
                    className={control}
                    inputMode="numeric"
                    maxLength={4}
                    value={h.cardLast4 ?? ''}
                    onChange={(e) => setRow(i, { cardLast4: e.target.value })}
                  />
                )}
              </Field>
            </div>
            {rows.length > 1 && (
              <button
                type="button"
                className="self-start text-sm text-ink-muted underline"
                onClick={() => setHolders(rows.filter((_, j) => j !== i))}
              >
                Remove {people.find((p) => p.id === h.personId)?.displayName ?? 'holder'}
              </button>
            )}
          </div>
        ))}
        {people.length > rows.length && (
          <button
            type="button"
            className={`${btn} self-start`}
            onClick={() => {
              const next = people.find((p) => !rows.some((h) => h.personId === p.id))
              if (next) setHolders([...rows, { personId: next.id, role: 'authorized' }])
            }}
          >
            Add holder
          </button>
        )}
        <p className="text-xs text-ink-muted">
          Spending goes to the cardholder named on the statement, otherwise to the primary holder.
        </p>
        {rows.length > 1 && (
          <label className="flex items-start gap-2 text-sm">
            <input
              type="checkbox"
              className="mt-1"
              checked={defaultShared}
              onChange={(e) => setDefaultShared(e.target.checked)}
            />
            <span>
              Share spending on this account
              <span className="block text-ink-muted">
                When the statement does not name the cardholder, count it for everyone, split
                equally, instead of the primary holder. A person or rule you set still wins.
              </span>
            </span>
          </label>
        )}
      </fieldset>

      {problem && <p className="text-sm text-ink-muted">{problem}</p>}
      <ErrorLine error={m.error ?? archive.error} />
      {confirmArchive && (
        <Banner tone="warn" title="Archive this account?">
          Its transactions stay. You can no longer import into it.
        </Banner>
      )}
      <div className="flex flex-wrap gap-2">
        <button type="submit" className={btnPrimary} disabled={!!problem || m.isPending}>
          {account ? 'Save' : 'Add account'}
        </button>
        <button type="button" className={btn} onClick={onDone}>
          Cancel
        </button>
        {account && (
          <button
            type="button"
            className={`${confirmBtn} ml-auto`}
            disabled={archive.isPending}
            onClick={() =>
              confirmArchive
                ? archive.mutate(account.id, { onSuccess: onDone })
                : setConfirmArchive(true)
            }
          >
            {confirmArchive ? 'Yes, archive' : 'Archive'}
          </button>
        )}
      </div>
    </form>
  )
}
