import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useCategoryIndex } from '../../api/hooks/categories'
import {
  type Receipt,
  useDeleteReceipt,
  useReceipt,
  useSaveReceipt,
} from '../../api/hooks/receipts'
import { CategoryPicker } from '../../components/CategoryPicker'
import { CategoryPill } from '../../components/CategoryPill'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { Sheet } from '../../components/Sheet'
import { btnPrimary, card, ErrorLine, input, Loading } from '../../components/ui'
import { shortDate } from '../../lib/dates'
import { formatMoney } from '../../lib/money'
import { AddReceipt } from './AddReceipt'
import { Crop } from './Crop'
import { doubtful, draftOf, type Edits, groups, type Line, noEdits, REST } from './draft'

const money = (cents: number) => formatMoney(cents, { sign: 'signed' })
const noop = () => {}

/** One receipt: what it splits into, and only the lines that need a person. */
export function ReceiptPage() {
  const { id = '' } = useParams()
  const q = useReceipt(id)
  if (!q.data)
    return (
      <>
        <PageHeader title="Receipt" />
        <Loading query={q} />
      </>
    )
  const r = q.data
  if (r.status === 'reading')
    return (
      <div className="flex flex-col gap-4">
        <div role="status">
          <EmptyState icon="receipt" title="Reading your receipt…">
            This takes a few seconds. You can leave: it will be split on its own if everything is
            clear.
          </EmptyState>
        </div>
        <Remove r={r} />
      </div>
    )
  if (r.status === 'failed') return <Failed r={r} />
  // Remounted when it is accepted, so that finished edits do not linger.
  return <Result key={r.status} r={r} />
}

function Failed({ r }: { r: Receipt }) {
  return (
    <div className="flex flex-col items-center gap-4">
      <EmptyState
        icon="alert"
        title={r.problem === 'unavailable' ? 'Receipts cannot be read here' : 'Too hard to read'}
      >
        {r.problem === 'unavailable'
          ? 'The server is missing a program it needs. The admin log says which one.'
          : 'Lay the receipt flat in good light and get all of it in the picture, edges included.'}
      </EmptyState>
      {r.problem !== 'unavailable' && <AddReceipt txnId={r.txn?.id}>Try another photo</AddReceipt>}
      <Remove r={r} />
    </div>
  )
}

function Result({ r }: { r: Receipt }) {
  const { index } = useCategoryIndex()
  const save = useSaveReceipt(r.id)
  const [edits, setEdits] = useState<Edits>(noEdits)
  const [picking, setPicking] = useState<string | undefined>()
  const edit = (e: Partial<Edits>) => setEdits((old) => ({ ...old, ...e }))

  const d = draftOf(r, edits)
  const parts = groups(d.lines)
  const check = doubtful(r)
  const done = r.status === 'done'
  const checkLines = done ? [] : d.lines.filter((l) => check.some((i) => i.id === l.id))
  const rest = d.lines.find((l) => l.id === REST)
  const picked = d.lines.find((l) => l.id === picking)
  // Accepted, but the charge that turned up goes by another name: only a person can tell.
  const unsplit = done && !r.txn && r.candidates.length > 0
  const changed = edits !== noEdits || unsplit
  const asks = checkLines.length > 0 || !!rest || !r.purchasedOn || !r.merchant

  return (
    <div className="mx-auto flex max-w-xl flex-col gap-4 pb-6">
      <header>
        <p className="flex items-center gap-1.5 text-sm font-medium text-brand">
          <Icon name={done ? 'check' : 'receipt'} className="size-4" />
          {unsplit
            ? 'One question'
            : done
              ? r.txn
                ? 'All split'
                : 'Saved'
              : asks
                ? 'Almost there'
                : 'Ready'}
        </p>
        <h1 className="font-serif text-[28px] font-semibold leading-[34px] tracking-tight">
          {d.merchant || 'Receipt'} · {money(d.total)}
        </h1>
        <p className="mt-1 text-sm text-ink-muted">
          {d.purchasedOn && `${shortDate(d.purchasedOn)} · `}
          <Charge r={r} />
        </p>
      </header>

      <section className={`${card} flex flex-col gap-3`} aria-label="By category">
        <div aria-hidden="true" className="flex h-3 gap-0.5 overflow-hidden rounded-full">
          {parts
            .filter((g) => g.cents > 0)
            .map((g) => (
              <i
                key={g.categoryId ?? ''}
                style={{ flexGrow: g.cents, flexBasis: 0, background: index.color(g.categoryId) }}
              />
            ))}
        </div>
        <div className="divide-y divide-border">
          {parts.map((g) => (
            <details key={g.categoryId ?? ''} className="group">
              <summary className="flex cursor-pointer list-none items-center gap-2 py-2.5 [&::-webkit-details-marker]:hidden">
                <i
                  aria-hidden="true"
                  className="size-2.5 shrink-0 rounded-full"
                  style={{ background: index.color(g.categoryId) }}
                />
                <span className="min-w-0 flex-1 truncate font-medium">
                  {index.path(g.categoryId) || 'No category yet'}
                  <span className="font-normal text-ink-muted"> · {g.lines.length}</span>
                </span>
                <span className="font-medium tabular-nums">{money(g.cents)}</span>
                <Icon
                  name="chevR"
                  className="size-4 text-ink-muted transition-transform group-open:rotate-90"
                />
              </summary>
              <ul className="m-0 mb-2 list-none p-0 pl-4">
                {g.lines.map((l) => (
                  <li key={l.id}>
                    <button
                      type="button"
                      className="flex min-h-10 w-full items-center gap-3 rounded-md px-2 text-left text-sm hover:bg-surface-2"
                      onClick={() => setPicking(l.id)}
                    >
                      <span className="min-w-0 flex-1 truncate">{l.name}</span>
                      <span className="tabular-nums text-ink-muted">
                        {money(l.netCents + l.taxCents)}
                      </span>
                      <span className="sr-only">, change category</span>
                    </button>
                  </li>
                ))}
              </ul>
            </details>
          ))}
        </div>
      </section>

      {!done && asks && (
        <section aria-label="To check" className="flex flex-col gap-3">
          {(!r.purchasedOn || !r.merchant) && (
            <div className={`${card} flex flex-wrap gap-3`}>
              {!r.merchant && (
                <label className="flex flex-1 flex-col gap-1 text-sm font-medium">
                  Which shop?
                  <input
                    className={`${input} w-full`}
                    maxLength={100}
                    value={edits.merchant ?? ''}
                    onChange={(e) => edit({ merchant: e.target.value })}
                  />
                </label>
              )}
              {!r.purchasedOn && (
                <label className="flex flex-1 flex-col gap-1 text-sm font-medium">
                  Which day?
                  <input
                    type="date"
                    className={`${input} w-full`}
                    value={edits.purchasedOn ?? ''}
                    onChange={(e) => edit({ purchasedOn: e.target.value })}
                  />
                </label>
              )}
            </div>
          )}
          {checkLines.map((l) => (
            <CheckLine
              key={l.id}
              r={r}
              line={l}
              price={edits.prices[l.id]}
              bad={d.badPrice(l.id)}
              onPrice={(p) => edit({ prices: { ...edits.prices, [l.id]: p } })}
              onPick={() => setPicking(l.id)}
            />
          ))}
          {rest && (
            <div className={`${card} flex flex-col gap-3`}>
              <p className="text-sm">
                <strong className="font-semibold">{money(rest.netCents)}</strong>{' '}
                {rest.netCents > 0
                  ? 'is on the receipt but not on the list. What was it?'
                  : 'too much is on the list. Fix a price, or say where to take it off.'}
              </p>
              <CategoryPill
                categoryId={rest.categoryId}
                emptyLabel="Choose"
                onClick={() => setPicking(REST)}
              />
              <details className="text-sm text-ink-muted">
                <summary className="cursor-pointer">The total or tax is wrong</summary>
                <div className="mt-2 flex gap-3">
                  <AmountField
                    label="Total"
                    cents={r.totalCents}
                    text={edits.total}
                    onChange={(total) => edit({ total })}
                  />
                  <AmountField
                    label="Tax"
                    cents={r.taxCents}
                    text={edits.tax}
                    onChange={(tax) => edit({ tax })}
                  />
                </div>
              </details>
            </div>
          )}
        </section>
      )}

      {!r.txn && (r.candidates.length > 1 || unsplit) && (
        <fieldset className={`${card} m-0 flex flex-col gap-2 text-sm`}>
          <legend className="float-left mb-1 font-medium">
            {r.candidates.length > 1 ? 'Which charge is it?' : 'Is this its charge?'}
          </legend>
          {r.candidates.map((t) => (
            <label key={t.id} className="flex min-h-9 items-center gap-2">
              <input
                type="radio"
                name="charge"
                className="size-4"
                checked={d.txnId === t.id}
                onChange={() => edit({ txnId: t.id })}
              />
              {t.merchant} · {shortDate(t.postedOn)}
            </label>
          ))}
        </fieldset>
      )}

      <ErrorLine error={save.error} />
      {(!done || changed) && (
        <button
          type="button"
          className={`${btnPrimary} h-11 w-full text-base`}
          disabled={!d.body || (unsplit && !d.txnId) || save.isPending}
          onClick={() => d.body && save.mutateAsync(d.body).then(() => setEdits(noEdits), noop)}
        >
          {unsplit ? 'Yes, split it' : done ? 'Save' : 'Looks right'}
        </button>
      )}
      {r.merchant && r.purchasedOn && (
        <details className="text-center text-sm text-ink-muted">
          <summary className="cursor-pointer list-none underline">Wrong shop or day?</summary>
          <div className="mt-2 flex gap-3 text-left">
            <label className="flex flex-1 flex-col gap-1">
              Shop
              <input
                className={`${input} w-full text-ink`}
                maxLength={100}
                value={edits.merchant ?? r.merchant}
                onChange={(e) => edit({ merchant: e.target.value })}
              />
            </label>
            <label className="flex flex-1 flex-col gap-1">
              Day
              <input
                type="date"
                className={`${input} w-full text-ink`}
                value={edits.purchasedOn ?? r.purchasedOn}
                onChange={(e) => edit({ purchasedOn: e.target.value })}
              />
            </label>
          </div>
        </details>
      )}
      <Remove r={r} />

      <Sheet
        open={!!picked}
        onClose={() => setPicking(undefined)}
        title={picked?.id === REST ? 'What was it?' : (picked?.name ?? '')}
      >
        {picked && (
          <>
            {picked.item && <Crop receipt={r} item={picked.item} />}
            <CategoryPicker
              value={picked.categoryId}
              kind="spend"
              onChange={(c) => {
                edit({ categories: { ...edits.categories, [picked.id]: c } })
                setPicking(undefined)
              }}
            />
          </>
        )}
      </Sheet>
    </div>
  )
}

/** Where the receipt stands with the card charge. */
function Charge({ r }: { r: Receipt }) {
  const t = r.txn ?? (r.candidates.length === 1 ? r.candidates[0] : undefined)
  if (!t)
    return r.candidates.length > 1
      ? 'More than one charge has this amount.'
      : r.refund
        ? 'The refund is not here yet. It is split by itself when the statement arrives.'
        : 'The charge is not here yet. It is split by itself when the statement arrives.'
  const link = (
    <Link to={`/transactions?month=${t.postedOn.slice(0, 7)}`} className="underline">
      {t.merchant}, {shortDate(t.postedOn)}
    </Link>
  )
  const differs = Math.abs(t.amountCents) !== r.totalCents
  return (
    <>
      {r.status === 'done' && !r.txn ? 'Perhaps ' : r.refund ? 'Refund to ' : 'Charged as '}
      {link}
      {differs && (
        <span className="text-warn"> for {formatMoney(t.amountCents, { sign: 'abs' })}</span>
      )}
    </>
  )
}

function CheckLine({
  r,
  line,
  price,
  bad,
  onPrice,
  onPick,
}: {
  r: Receipt
  line: Line
  price?: string
  bad: boolean
  onPrice: (text: string) => void
  onPick: () => void
}) {
  const item = line.item
  if (!item) return null
  return (
    <div className={`${card} flex flex-col gap-3`}>
      <Crop receipt={r} item={item} />
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{line.name}</span>
        {item.unsure ? (
          <input
            aria-label={`Price of ${line.name}`}
            aria-invalid={bad}
            inputMode="decimal"
            className={`${input} w-24 text-right tabular-nums ${bad ? 'border-danger' : ''}`}
            value={price ?? (item.netCents / 100).toFixed(2)}
            onChange={(e) => onPrice(e.target.value)}
          />
        ) : (
          <span className="text-sm tabular-nums">{money(line.netCents)}</span>
        )}
      </div>
      <div>
        <CategoryPill
          categoryId={line.categoryId}
          emptyLabel="What is it?"
          suggested={item.categorySource === 'guess' && line.categoryId === item.categoryId}
          onClick={onPick}
        />
      </div>
    </div>
  )
}

function AmountField({
  label,
  cents,
  text,
  onChange,
}: {
  label: string
  cents: number
  text?: string
  onChange: (text: string) => void
}) {
  return (
    <label className="flex flex-1 flex-col gap-1">
      {label}
      <input
        inputMode="decimal"
        className={`${input} w-full text-ink tabular-nums`}
        value={text ?? (cents / 100).toFixed(2)}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  )
}

function Remove({ r }: { r: Receipt }) {
  const remove = useDeleteReceipt(r.id)
  const navigate = useNavigate()
  const [sure, setSure] = useState(false)
  return (
    <div className="flex flex-col items-center gap-1">
      <button
        type="button"
        className="h-9 px-2 text-sm text-ink-muted underline"
        disabled={remove.isPending}
        onClick={() =>
          sure
            ? remove.mutateAsync().then(() => navigate('/', { replace: true }), noop)
            : setSure(true)
        }
      >
        {sure
          ? r.status === 'done'
            ? 'Yes, remove it and undo the split'
            : 'Yes, remove it'
          : 'Remove this receipt'}
      </button>
      <ErrorLine error={remove.error} />
    </div>
  )
}
