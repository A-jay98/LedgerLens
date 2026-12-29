import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '../../api/client'
import { useAccounts } from '../../api/hooks/accounts'
import { useCategoryIndex } from '../../api/hooks/categories'
import { usePersons } from '../../api/hooks/household'
import { useNamePlace } from '../../api/hooks/places'
import {
  type Txn,
  type TxnUpdate,
  useDeclineEstimate,
  useUpdateTransaction,
} from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { CategoryPicker } from '../../components/CategoryPicker'
import { CategoryPill } from '../../components/CategoryPill'
import { PersonAvatar } from '../../components/PersonAvatar'
import { Segmented } from '../../components/Segmented'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input } from '../../components/ui'
import { must } from '../../lib/api'
import { shortDate } from '../../lib/dates'
import { ReceiptRow } from '../receipts/AddReceipt'
import { EditSheetLinks } from './EditSheetLinks'
import { SplitEditor } from './SplitEditor'

type Kind = Txn['kind']

const KIND_LABEL: Record<Kind, string> = {
  spend: 'Spending',
  income: 'Money in',
  transfer: 'Transfer between our accounts',
  card_payment: 'Card payment',
  refund: 'Refund',
  fee: 'Fee',
  interest: 'Interest',
}
/** Kinds that are neither in nor out, so they carry no category. */
const MOVES: Kind[] = ['transfer', 'card_payment']

function kindOptions(txn: Txn): Kind[] {
  const base: Kind[] =
    txn.amountCents > 0
      ? ['income', 'refund', 'transfer', 'card_payment']
      : ['spend', 'transfer', 'card_payment']
  return base.includes(txn.kind) ? base : [txn.kind, ...base]
}

const PERSON_NOTE: Partial<Record<NonNullable<Txn['personSource']>, string>> = {
  cardholder: 'From the cardholder named on the statement.',
  primary:
    'The statement does not name the cardholder, so this went to the primary holder of the account.',
  rule: 'Set by a rule for this merchant.',
  account: 'This account is shared by default.',
}

/** Value of the Who control for "counted for everyone". */
const SHARED = '__shared'

/** The edit sheet: one transaction, opened from the list or from Review. */
export function EditSheet({
  txn,
  onClose,
  onSaved,
}: {
  txn: Txn | undefined
  onClose: () => void
  /** Called with the saved transaction, after the sheet's own work is done. */
  onSaved?: (t: Txn) => void
}) {
  return (
    <Sheet open={!!txn} onClose={onClose} title="Edit transaction">
      {txn && <EditForm key={txn.id} txn={txn} onClose={onClose} onSaved={onSaved} />}
    </Sheet>
  )
}

const label = 'mb-2 text-xs font-semibold uppercase tracking-wide text-ink-muted'

function EditForm({
  txn,
  onClose,
  onSaved,
}: {
  txn: Txn
  onClose: () => void
  onSaved?: (t: Txn) => void
}) {
  const { index } = useCategoryIndex()
  const persons = usePersons().data ?? []
  const account = useAccounts().data?.find((a) => a.id === txn.accountId)
  const update = useUpdateTransaction()
  const namePlace = useNamePlace()

  const [category, setCategory] = useState(txn.categoryId)
  const [person, setPerson] = useState(txn.personId)
  const [shared, setShared] = useState(txn.shared)
  const [kind, setKind] = useState<Kind>(txn.kind)
  const [note, setNote] = useState(txn.note)
  const [placeName, setPlaceName] = useState(txn.merchant)
  // Naming can fold this merchant into another; a retry after a failed second step must use the result.
  const [place, setPlace] = useState({ id: txn.merchantId, name: txn.merchant })
  // A first answer is almost always meant for every future charge from the merchant.
  const [rule, setRule] = useState(
    txn.review === 'new_merchant' || txn.review === 'unsure' || txn.categorySource === 'llm',
  )
  const [splitting, setSplitting] = useState(false)

  const moves = MOVES.includes(kind)
  const credit = txn.amountCents > 0
  const categoryChanged = !moves && category !== undefined && category !== txn.categoryId
  const personChanged = !shared && person !== undefined && person !== txn.personId
  const sharedChanged = shared && !txn.shared
  const kindChanged = kind !== txn.kind
  const noteChanged = note.trim() !== txn.note
  const nameChanged = placeName.trim() !== '' && placeName.trim() !== place.name
  const suggested = txn.suggestedCategoryId
  const split = txn.splits.length > 0
  const estimate = split && txn.splits.every((s) => s.source === 'estimate')
  const decline = useDeclineEstimate()

  // Review is answered by changing something, or by confirming a category (or a transfer) that is
  // already there. A row with no category cannot be confirmed as it is.
  const confirming =
    !!txn.review &&
    !categoryChanged &&
    !personChanged &&
    !sharedChanged &&
    !kindChanged &&
    (moves || !!txn.categoryId)

  const save = () => {
    const body: TxnUpdate = {}
    if (categoryChanged) body.categoryId = category
    if (personChanged) body.personId = person
    if (sharedChanged) body.shared = true
    if (kindChanged) body.kind = kind
    if (noteChanged) body.note = note.trim()
    // Confirming what is already there still answers the question Review asked.
    if (confirming) {
      if (!moves) body.categoryId = txn.categoryId
      else if (shared) body.shared = true
      else if (person) body.personId = person
      else body.kind = kind
    }
    if (rule) {
      const r = {
        category: !moves && body.categoryId !== undefined,
        person: personChanged || sharedChanged,
        kind: kindChanged,
      }
      if (r.category || r.person || r.kind) body.rule = r
    }
    const done = (t: Txn) => (onSaved ? onSaved(t) : onClose())
    const patch = () => update.mutate({ id: txn.id, ...body }, { onSuccess: done })
    if (!nameChanged) return patch()
    // Naming first: it may fold this merchant into another, and the rule below should follow it.
    namePlace.mutate(
      { id: place.id, name: placeName.trim() },
      {
        onSuccess: async (p) => {
          setPlace({ id: p.id, name: p.name })
          setPlaceName(p.name)
          if (Object.keys(body).length) return patch()
          done(must(await api.GET('/transactions/{id}', { params: { path: { id: txn.id } } })))
        },
      },
    )
  }

  const dirty =
    categoryChanged ||
    personChanged ||
    sharedChanged ||
    kindChanged ||
    noteChanged ||
    nameChanged ||
    confirming

  return (
    <>
      <div>
        <p className="text-lg font-semibold">
          {txn.merchant} · <Amount cents={txn.amountCents} />
        </p>
        <p className="text-sm text-ink-muted">
          {shortDate(txn.postedOn)}
          {account ? ` · ${account.name}${account.last4 ? ` •${account.last4}` : ''}` : ''}
        </p>
      </div>
      <pre className="m-0 whitespace-pre-wrap break-words rounded-md bg-surface-2 p-2 font-mono text-xs">
        {txn.description}
      </pre>

      {suggested && (
        <div className="flex items-center justify-between gap-3 rounded-md border border-border bg-surface-2 p-3">
          <div className="min-w-0">
            <p className="text-sm text-ink-muted">
              {txn.review === 'unsure' ? 'Unsure suggestion' : 'Suggested'} by the LLM from the
              descriptor only
            </p>
            <CategoryPill categoryId={suggested} suggested />
          </div>
          {category === suggested ? (
            <span className="text-sm font-medium text-brand">Selected</span>
          ) : (
            <button
              type="button"
              className={btn}
              onClick={() => {
                setCategory(suggested)
                if (MOVES.includes(kind)) setKind(credit ? 'income' : 'spend')
              }}
            >
              Use
            </button>
          )}
        </div>
      )}

      <div>
        <p className={label}>{credit ? 'What is this?' : 'Kind'}</p>
        <Segmented
          label="Kind"
          value={kind}
          onChange={setKind}
          className="flex-wrap"
          options={kindOptions(txn).map((k) => ({ value: k, label: KIND_LABEL[k] }))}
        />
        {moves && (
          <p className="mt-2 text-sm text-ink-muted">
            Transfers and card payments are neither in nor out, so they do not count twice.
          </p>
        )}
      </div>

      {!moves && kind !== 'income' && <ReceiptRow txn={txn} />}

      {!moves && !split && (
        <CategoryPicker
          value={category}
          onChange={setCategory}
          kind={kind === 'income' ? 'income' : 'spend'}
        />
      )}
      {estimate && !splitting && (
        <div className="flex flex-col gap-2 rounded-xl bg-warn-soft p-3 text-sm text-warn">
          <p>
            <strong>Estimate.</strong> No receipt for this trip, so it is split like your past
            receipts here:{' '}
            {txn.splits.map((s) => index.path(s.categoryId) || 'No category').join(', ')}. Add the
            receipt to make it exact.
          </p>
          <div>
            <button
              type="button"
              className={btn}
              disabled={decline.isPending}
              onClick={() => decline.mutate(txn.id, { onSuccess: onClose })}
            >
              Remove estimate
            </button>
          </div>
          <ErrorLine error={decline.error} />
        </div>
      )}
      {split && !estimate && !splitting && (
        <p className="text-sm text-ink-muted">
          Split into {txn.splits.length} parts:{' '}
          {txn.splits.map((s) => index.path(s.categoryId) || 'No category').join(', ')}.
        </p>
      )}

      {persons.length > 1 && (
        <div>
          <p className={label}>Who</p>
          <Segmented
            label="Who spent it"
            value={shared ? SHARED : (person ?? '')}
            onChange={(v) => {
              setShared(v === SHARED)
              if (v !== SHARED) setPerson(v)
            }}
            options={[
              ...persons.map((p) => ({
                value: p.id,
                label: (
                  <>
                    <PersonAvatar personId={p.id} className="size-5" />
                    {p.displayName}
                  </>
                ),
              })),
              {
                value: SHARED,
                label: (
                  <>
                    <PersonAvatar shared className="size-5" />
                    {persons.length === 2 ? 'Both' : 'Everyone'}
                  </>
                ),
              },
            ]}
          />
          {shared && (
            <p className="mt-2 text-sm text-ink-muted">
              Counts once for the household, split equally. Each person's view shows their share.
            </p>
          )}
          {txn.personSource &&
            !personChanged &&
            !sharedChanged &&
            PERSON_NOTE[txn.personSource] && (
              <p className="mt-2 text-sm text-ink-muted">{PERSON_NOTE[txn.personSource]}</p>
            )}
        </div>
      )}

      <label className="flex flex-col gap-1 text-sm">
        <span className={label}>Place name</span>
        <input
          className={`${input} w-full`}
          aria-label="Place name"
          value={placeName}
          maxLength={80}
          onChange={(e) => setPlaceName(e.target.value)}
        />
        <span className="text-ink-muted">
          Applies to every charge with this descriptor. A name another place has joins them. Never
          sent to an LLM.
        </span>
      </label>

      <label className="flex flex-col gap-1 text-sm">
        <span className={label}>Note</span>
        <input
          className={`${input} w-full`}
          value={note}
          maxLength={500}
          placeholder="Optional. A note does not clear Review."
          onChange={(e) => setNote(e.target.value)}
        />
      </label>

      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-1 size-4"
          checked={rule}
          onChange={(e) => setRule(e.target.checked)}
        />
        <span>
          Always use this for <span className="font-mono">{txn.merchant}</span>
          <span className="block text-ink-muted">
            Remembers the category, person or kind you choose for every charge from this merchant,
            past and future, except ones you set yourself.
          </span>
        </span>
      </label>

      <EditSheetLinks txn={txn} />

      {splitting ? (
        <SplitEditor
          txn={txn}
          onCancel={() => setSplitting(false)}
          onSaved={(t) => (onSaved ? onSaved(t) : onClose())}
        />
      ) : (
        <>
          <ErrorLine error={namePlace.error ?? update.error} />
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className={btnPrimary}
              disabled={!dirty || update.isPending || namePlace.isPending}
              onClick={save}
            >
              {onSaved ? 'Save and next' : 'Save'}
            </button>
            {!moves && !credit && (
              <Link to={`/orders?txn=${txn.id}`} className={`${btn} inline-flex items-center`}>
                Split by order…
              </Link>
            )}
            {!moves && (
              <button type="button" className={btn} onClick={() => setSplitting(true)}>
                {split ? 'Change split' : 'Split…'}
              </button>
            )}
            <button type="button" className={btn} onClick={onClose}>
              Cancel
            </button>
          </div>
        </>
      )}
    </>
  )
}
