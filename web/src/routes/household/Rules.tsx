import { useEffect, useRef, useState } from 'react'
import { useAccounts } from '../../api/hooks/accounts'
import { usePersons } from '../../api/hooks/household'
import {
  type Rule,
  type RuleWrite,
  useCreateRule,
  useDeleteRule,
  usePreviewRule,
  useRules,
  useUpdateRule,
} from '../../api/hooks/rules'
import { Amount } from '../../components/Amount'
import { Banner } from '../../components/Banner'
import { CategoryPicker } from '../../components/CategoryPicker'
import { CategoryPill } from '../../components/CategoryPill'
import { Chip } from '../../components/Chip'
import { EmptyState } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { PersonAvatar } from '../../components/PersonAvatar'
import { Segmented } from '../../components/Segmented'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, Loading } from '../../components/ui'
import { parseMoney } from '../../lib/money'
import { confirmBtn, control, Field, Select } from './fields'

const MATCH_LABEL: Record<Rule['matchType'], string> = {
  merchant: 'Merchant is',
  prefix: 'Starts with',
  contains: 'Contains',
  regex: 'Regex',
}
const SOURCE_LABEL: Record<Rule['source'], string> = { user: 'You', llm: 'LLM', seed: 'Built-in' }
/** Value of the person select for "shared by everyone". */
const SHARED = '__shared'

const KINDS: NonNullable<Rule['kind']>[] = [
  'spend',
  'income',
  'transfer',
  'card_payment',
  'refund',
  'fee',
  'interest',
]
const KIND_LABEL: Record<NonNullable<Rule['kind']>, string> = {
  spend: 'Spending',
  income: 'Income',
  transfer: 'Transfer',
  card_payment: 'Card payment',
  refund: 'Refund',
  fee: 'Fee',
  interest: 'Interest',
}

type Editing = { rule?: Rule } | null

export function Rules() {
  const rules = useRules()
  const accounts = useAccounts()
  const [editing, setEditing] = useState<Editing>(null)
  const accountName = (id?: string) => accounts.data?.find((a) => a.id === id)?.name

  return (
    <section className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">
          Rules sort new transactions. Yours run first, then the LLM's, then the built-in ones;
          within each, the more specific rule wins.
        </p>
        <button
          type="button"
          className={`${btnPrimary} shrink-0 whitespace-nowrap`}
          onClick={() => setEditing({})}
        >
          <Icon name="plus" className="mr-1 inline size-4" />
          Add rule
        </button>
      </div>
      <Loading query={rules} />
      {rules.data?.length === 0 && (
        <EmptyState icon="list" title="No rules yet">
          Fix a category in Review and tick "Always use this" to make one, or add one here.
        </EmptyState>
      )}
      {rules.data && rules.data.length > 0 && (
        <div className={'rounded-lg border border-border bg-surface'}>
          <div
            aria-hidden="true"
            className="hidden grid-cols-[minmax(0,2fr)_minmax(0,1.5fr)_minmax(0,1fr)_80px_56px_64px] gap-3 border-b border-border px-4 py-2 text-xs font-semibold uppercase tracking-wide text-ink-muted md:grid"
          >
            <span>When it matches</span>
            <span>Sets</span>
            <span>Person</span>
            <span>Made by</span>
            <span className="text-right">Used</span>
            <span />
          </div>
          <ul className="divide-y divide-border">
            {rules.data.map((r) => (
              <li
                key={r.id}
                className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 md:grid md:grid-cols-[minmax(0,2fr)_minmax(0,1.5fr)_minmax(0,1fr)_80px_56px_64px] md:items-center md:gap-3"
              >
                <div className="min-w-0 basis-full md:basis-auto">
                  <span className="text-xs text-ink-muted">{MATCH_LABEL[r.matchType]} </span>
                  <span className="break-all font-mono text-sm">{r.pattern}</span>
                  <Conditions rule={r} accountName={accountName(r.accountId)} />
                </div>
                <div className="flex basis-full flex-wrap items-center gap-1.5 md:basis-auto">
                  {r.categoryId && <CategoryPill categoryId={r.categoryId} />}
                  {r.kind && <Chip>{KIND_LABEL[r.kind]}</Chip>}
                </div>
                <div className="flex items-center gap-2 text-sm">
                  {r.shared ? (
                    <>
                      <PersonAvatar shared />
                      <span>Shared</span>
                    </>
                  ) : r.personId ? (
                    <PersonAvatar personId={r.personId} />
                  ) : (
                    <span className="text-ink-muted">Account holder</span>
                  )}
                </div>
                <span className="text-sm text-ink-muted">
                  <span className="md:hidden">Made by </span>
                  {SOURCE_LABEL[r.source]}
                </span>
                <span className="text-sm tabular-nums text-ink-muted md:text-right">
                  {r.hits}
                  <span className="md:hidden"> used</span>
                </span>
                <button
                  type="button"
                  className={`${btn} ml-auto`}
                  aria-label={`Edit rule ${r.pattern}`}
                  onClick={() => setEditing({ rule: r })}
                >
                  Edit
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
      <Sheet
        open={!!editing}
        onClose={() => setEditing(null)}
        title={editing?.rule ? 'Edit rule' : 'Add rule'}
      >
        {editing && (
          <RuleEditor
            key={editing.rule?.id ?? 'new'}
            rule={editing.rule}
            onDone={() => setEditing(null)}
          />
        )}
      </Sheet>
    </section>
  )
}

function Conditions({ rule: r, accountName }: { rule: Rule; accountName?: string }) {
  const bits = [
    accountName && `on ${accountName}`,
    r.direction && (r.direction === 'in' ? 'money in' : 'money out'),
    r.minAbsCents !== undefined && `from $${(r.minAbsCents / 100).toFixed(2)}`,
    r.maxAbsCents !== undefined && `up to $${(r.maxAbsCents / 100).toFixed(2)}`,
  ].filter(Boolean)
  return bits.length > 0 ? <p className="text-xs text-ink-muted">{bits.join(' · ')}</p> : null
}

const dollars = (c?: number) => (c === undefined ? '' : (c / 100).toFixed(2))

export function RuleEditor({ rule, onDone }: { rule?: Rule; onDone: () => void }) {
  const accounts = useAccounts()
  const persons = usePersons()
  const create = useCreateRule()
  const update = useUpdateRule()
  const del = useDeleteRule()
  const preview = usePreviewRule()
  const [matchType, setMatchType] = useState<Rule['matchType']>(rule?.matchType ?? 'merchant')
  const [pattern, setPattern] = useState(rule?.pattern ?? '')
  const [accountId, setAccountId] = useState(rule?.accountId ?? '')
  const [direction, setDirection] = useState<'' | 'in' | 'out'>(rule?.direction ?? '')
  const [min, setMin] = useState(dollars(rule?.minAbsCents))
  const [max, setMax] = useState(dollars(rule?.maxAbsCents))
  const [categoryId, setCategoryId] = useState(rule?.categoryId ?? '')
  const [personId, setPersonId] = useState(rule?.shared ? SHARED : (rule?.personId ?? ''))
  const [kind, setKind] = useState<Rule['kind'] | ''>(rule?.kind ?? '')
  const [initiallyOpen] = useState(
    !!(rule?.accountId || rule?.direction || rule?.minAbsCents || rule?.maxAbsCents),
  )
  const [applyToPast, setApplyToPast] = useState(true)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const minCents = min.trim() === '' ? undefined : parseMoney(min)
  const maxCents = max.trim() === '' ? undefined : parseMoney(max)
  const amountsBad =
    (min.trim() !== '' && (minCents === undefined || minCents < 0)) ||
    (max.trim() !== '' && (maxCents === undefined || maxCents < 0)) ||
    (minCents !== undefined && maxCents !== undefined && minCents > maxCents)

  const body: RuleWrite = {
    matchType,
    pattern: pattern.trim(),
    applyToPast,
    ...(accountId && { accountId }),
    ...(direction && { direction }),
    ...(minCents !== undefined && !amountsBad && { minAbsCents: minCents }),
    ...(maxCents !== undefined && !amountsBad && { maxAbsCents: maxCents }),
    ...(categoryId && { categoryId }),
    ...(personId === SHARED ? { shared: true } : personId && { personId }),
    ...(kind && { kind }),
  }
  const hasSetter = !!(categoryId || personId || kind)

  // Live preview: works before a setter is chosen. Debounced; the latest answer wins.
  const previewRef = useRef(preview.mutate)
  previewRef.current = preview.mutate
  const key = JSON.stringify({ ...body, applyToPast: undefined })
  const resetPreview = preview.reset
  useEffect(() => {
    resetPreview()
    if (!body.pattern || amountsBad) return
    const t = setTimeout(() => previewRef.current(JSON.parse(key) as RuleWrite), 300)
    return () => clearTimeout(t)
  }, [key, amountsBad, body.pattern, resetPreview])

  const m = rule ? update : create
  const canSave = !!body.pattern && hasSetter && !amountsBad && !m.isPending
  const save = () => {
    if (!canSave) return
    if (rule) update.mutate({ id: rule.id, ...body }, { onSuccess: onDone })
    else create.mutate(body, { onSuccess: onDone })
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        save()
      }}
    >
      {rule?.source === 'seed' && (
        <Banner tone="warn" title="This is a built-in rule">
          Saving makes it yours, and the edited rule will apply to all accounts, not only the kind
          of account the built-in one was limited to.
        </Banner>
      )}
      <div className="flex flex-col gap-1">
        <span className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
          When the transaction
        </span>
        <Segmented<Rule['matchType']>
          label="Match type"
          value={matchType}
          onChange={setMatchType}
          className="max-w-full overflow-x-auto"
          options={(Object.keys(MATCH_LABEL) as Rule['matchType'][]).map((v) => ({
            value: v,
            label: MATCH_LABEL[v],
          }))}
        />
      </div>
      <Field
        label="Text"
        hint={
          matchType === 'merchant'
            ? 'The merchant name as shown in your transactions.'
            : matchType === 'regex'
              ? 'A Go (RE2) regular expression, matched against the statement text.'
              : 'Matched against the statement text, ignoring case.'
        }
      >
        {(id) => (
          <input
            id={id}
            className={`${control} font-mono`}
            value={pattern}
            maxLength={200}
            onChange={(e) => setPattern(e.target.value)}
          />
        )}
      </Field>

      <div
        role="status"
        aria-live="polite"
        className="rounded-md border border-border bg-surface-2 p-3 text-sm"
      >
        {!body.pattern ? (
          <span className="text-ink-muted">Type some text to see what it would match.</span>
        ) : preview.isPending ? (
          <span className="text-ink-muted">Checking…</span>
        ) : preview.isError ? (
          <ErrorLine error={preview.error} />
        ) : preview.data ? (
          <>
            <strong>
              Matches {preview.data.matches} transaction{preview.data.matches === 1 ? '' : 's'}
            </strong>
            <ul className="mt-1 flex flex-col gap-0.5 text-ink-muted">
              {preview.data.sample.slice(0, 3).map((t) => (
                <li key={t.id} className="flex justify-between gap-3">
                  <span className="truncate">
                    {t.postedOn} · {t.merchant}
                  </span>
                  <Amount cents={t.amountCents} />
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>

      <details className="rounded-md border border-border p-3" open={initiallyOpen}>
        <summary className="cursor-pointer text-sm font-medium">Only when… (optional)</summary>
        <div className="mt-3 flex flex-col gap-3">
          <Field label="Account">
            {(id) => (
              <Select
                id={id}
                value={accountId}
                onChange={setAccountId}
                options={[
                  { value: '', label: 'Any account' },
                  ...(accounts.data ?? [])
                    .filter((a) => !a.archived)
                    .map((a) => ({ value: a.id, label: a.name })),
                ]}
              />
            )}
          </Field>
          <Field label="Direction">
            {(id) => (
              <Select
                id={id}
                value={direction}
                onChange={(v) => setDirection(v as '' | 'in' | 'out')}
                options={[
                  { value: '', label: 'Money in or out' },
                  { value: 'out', label: 'Money out' },
                  { value: 'in', label: 'Money in' },
                ]}
              />
            )}
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="At least ($)">
              {(id) => (
                <input
                  id={id}
                  className={control}
                  inputMode="decimal"
                  value={min}
                  onChange={(e) => setMin(e.target.value)}
                />
              )}
            </Field>
            <Field label="At most ($)">
              {(id) => (
                <input
                  id={id}
                  className={control}
                  inputMode="decimal"
                  value={max}
                  onChange={(e) => setMax(e.target.value)}
                />
              )}
            </Field>
          </div>
          {amountsBad && (
            <p className="text-sm text-danger">
              Enter amounts as dollars, with at least no greater than at most.
            </p>
          )}
        </div>
      </details>

      <div className="flex flex-col gap-3">
        <span className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
          Then set
        </span>
        <CategoryPicker value={categoryId || undefined} onChange={setCategoryId} />
        {categoryId && (
          <button
            type="button"
            className="self-start text-sm text-ink-muted underline"
            onClick={() => setCategoryId('')}
          >
            Don't set a category
          </button>
        )}
        <div className="grid grid-cols-2 gap-3">
          <Field label="Person">
            {(id) => (
              <Select
                id={id}
                value={personId}
                onChange={setPersonId}
                options={[
                  { value: '', label: 'Account holder' },
                  ...(persons.data ?? []).map((p) => ({ value: p.id, label: p.displayName })),
                  {
                    value: SHARED,
                    label:
                      (persons.data?.length ?? 0) === 2 ? 'Both (shared)' : 'Everyone (shared)',
                  },
                ]}
              />
            )}
          </Field>
          <Field label="Type">
            {(id) => (
              <Select
                id={id}
                value={kind ?? ''}
                onChange={(v) => setKind(v as Rule['kind'] | '')}
                options={[
                  { value: '', label: 'Leave as is' },
                  ...KINDS.map((k) => ({ value: k, label: KIND_LABEL[k] })),
                ]}
              />
            )}
          </Field>
        </div>
        {!hasSetter && (
          <p className="text-sm text-ink-muted">Choose a category, person or type for it to set.</p>
        )}
      </div>

      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-1"
          checked={applyToPast}
          onChange={(e) => setApplyToPast(e.target.checked)}
        />
        <span>
          Also apply to past transactions
          <span className="block text-xs text-ink-muted">
            Anything you set by hand is left alone.
          </span>
        </span>
      </label>

      <ErrorLine error={m.error ?? del.error} />
      <div className="flex flex-wrap gap-2">
        <button type="submit" className={btnPrimary} disabled={!canSave}>
          {rule ? 'Save rule' : 'Add rule'}
        </button>
        <button type="button" className={btn} onClick={onDone}>
          Cancel
        </button>
        {rule && (
          <button
            type="button"
            className={`${confirmBtn} ml-auto`}
            disabled={del.isPending}
            onClick={() =>
              confirmDelete ? del.mutate(rule.id, { onSuccess: onDone }) : setConfirmDelete(true)
            }
          >
            {confirmDelete ? 'Yes, delete' : 'Delete'}
          </button>
        )}
      </div>
    </form>
  )
}
