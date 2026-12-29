import { useState } from 'react'
import { Link } from 'react-router'
import {
  type OrderMatch,
  receiptOf,
  useDecideOrderMatch,
  useDeleteOrder,
  useSplitByOrder,
} from '../../api/hooks/orders'
import type { Txn } from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input } from '../../components/ui'
import { shortDate } from '../../lib/dates'
import { formatMoney, parseMoney } from '../../lib/money'
import { useCategoryOptions } from './useCategoryOptions'

/** Splits an online charge by what was in the order. */
export function ItemiseSheet({
  txn,
  matches,
  onClose,
}: {
  txn: Txn | undefined
  matches: OrderMatch[]
  onClose: () => void
}) {
  return (
    <Sheet open={!!txn} onClose={onClose} title="Split an online order">
      {txn && <Body key={txn.id} txn={txn} matches={matches} onClose={onClose} />}
    </Sheet>
  )
}

/** The error shows under the form; the promise is only for closing the sheet. */
const noop = () => {}

const heading = 'text-xs font-semibold uppercase tracking-wide text-ink-muted'

function CategorySelect({
  label,
  value,
  onChange,
}: {
  label: string
  value: string
  onChange: (id: string) => void
}) {
  const options = useCategoryOptions()
  return (
    <select
      className={`${input} w-full`}
      aria-label={label}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    >
      <option value="">No category</option>
      {options.map((o) => (
        <option key={o.id} value={o.id}>
          {o.path}
        </option>
      ))}
    </select>
  )
}

function Body({ txn, matches, onClose }: { txn: Txn; matches: OrderMatch[]; onClose: () => void }) {
  const confirmed = matches.find((m) => m.status === 'confirmed')
  const suggested = matches.filter((m) => m.status === 'suggested')
  return (
    <>
      <div>
        <p className="text-lg font-semibold">
          {txn.merchant} · <Amount cents={txn.amountCents} />
        </p>
        <p className="text-sm text-ink-muted">{shortDate(txn.postedOn)}</p>
      </div>
      {confirmed ? (
        <Done match={confirmed} onClose={onClose} />
      ) : (
        <>
          {suggested.map((m) => (
            <Suggestion key={m.id} txn={txn} match={m} onClose={onClose} />
          ))}
          <TypeIn txn={txn} onClose={onClose} />
        </>
      )}
    </>
  )
}

function Done({ match, onClose }: { match: OrderMatch; onClose: () => void }) {
  const remove = useDeleteOrder()
  const receipt = receiptOf(match.order)
  if (receipt)
    return (
      <p className="text-sm text-ink-muted">
        Split by its receipt.{' '}
        <Link to={`/receipts/${receipt}`} className="font-medium text-brand underline">
          See the receipt
        </Link>
      </p>
    )
  return (
    <section aria-label="Split by order" className="flex flex-col gap-3">
      <p className="text-sm text-ink-muted">
        {match.order.source === 'manual'
          ? 'Split by the items you typed in'
          : `Split by order ${match.order.orderRef}`}
        . Remove the order to undo the split. The charge itself stays.
      </p>
      <ul className="m-0 flex list-none flex-col gap-1 p-0 text-sm">
        {match.order.items.map((it) => (
          <li key={it.id} className="flex justify-between gap-3">
            <span className="min-w-0 truncate">{it.name}</span>
            <span className="tabular-nums">{formatMoney(it.totalCents, { sign: 'abs' })}</span>
          </li>
        ))}
      </ul>
      <ErrorLine error={remove.error} />
      <div className="flex gap-2">
        <button
          type="button"
          className={btn}
          disabled={remove.isPending}
          onClick={() => remove.mutateAsync(match.order.id).then(onClose, noop)}
        >
          Remove order
        </button>
        <button type="button" className={btn} onClick={onClose}>
          Close
        </button>
      </div>
    </section>
  )
}

/** A proposed order (from an import or by amount): pick categories, then confirm or turn it down. */
function Suggestion({ txn, match, onClose }: { txn: Txn; match: OrderMatch; onClose: () => void }) {
  const decide = useDecideOrderMatch()
  const [cats, setCats] = useState<Record<string, string>>(() =>
    Object.fromEntries(match.order.items.map((i) => [i.id, i.categoryId ?? ''])),
  )
  const charge = Math.abs(txn.amountCents)
  const diff = charge - match.scopeCents
  return (
    <section
      aria-label={`Order ${match.order.orderRef}`}
      className="flex flex-col gap-3 rounded-md border border-border bg-surface-2 p-3"
    >
      <div>
        <p className="font-medium">
          Order {match.order.orderRef} · {shortDate(match.order.orderedOn)}
        </p>
        <p className="text-sm text-ink-muted">
          Items add up to {formatMoney(match.scopeCents, { sign: 'abs' })}
          {diff === 0
            ? ', the same as the charge.'
            : `; the charge is ${formatMoney(Math.abs(diff), { sign: 'abs' })} ${diff > 0 ? 'more' : 'less'}, spread over the items in proportion.`}
        </p>
      </div>
      {match.order.items.map((it) => (
        <div
          key={it.id}
          className="flex flex-wrap items-center gap-2 border-b border-border pb-3 last:border-0 last:pb-0"
        >
          <span className="min-w-0 flex-1 truncate text-sm">{it.name}</span>
          <span className="text-sm tabular-nums">
            {formatMoney(it.totalCents, { sign: 'abs' })}
          </span>
          <CategorySelect
            label={`Category for ${it.name}`}
            value={cats[it.id] ?? ''}
            onChange={(id) => setCats((c) => ({ ...c, [it.id]: id }))}
          />
        </div>
      ))}
      <ErrorLine error={decide.error} />
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          className={btnPrimary}
          disabled={decide.isPending}
          onClick={() =>
            decide
              .mutateAsync({
                id: match.id,
                status: 'confirmed',
                apply: {
                  mode: 'split',
                  itemCategories: match.order.items.map((i) => ({
                    itemId: i.id,
                    categoryId: cats[i.id] || undefined,
                  })),
                },
              })
              .then(onClose, noop)
          }
        >
          Split by this order
        </button>
        <button
          type="button"
          className={btn}
          disabled={decide.isPending}
          onClick={() => decide.mutate({ id: match.id, status: 'rejected' })}
        >
          Not this order
        </button>
      </div>
    </section>
  )
}

type Row = { key: number; name: string; amount: string; categoryId: string }

/** Type in what was bought. What the items do not cover (shipping, tax, a discount) is spread over them. */
function TypeIn({ txn, onClose }: { txn: Txn; onClose: () => void }) {
  const save = useSplitByOrder()
  const charge = Math.abs(txn.amountCents)
  const [next, setNext] = useState(2)
  const [rows, setRows] = useState<Row[]>([
    { key: 0, name: '', amount: '', categoryId: txn.categoryId ?? '' },
    { key: 1, name: '', amount: '', categoryId: '' },
  ])
  const patch = (key: number, p: Partial<Row>) =>
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...p } : r)))

  const filled = rows.filter((r) => r.name.trim() !== '' || r.amount.trim() !== '')
  const cents = filled.map((r) => parseMoney(r.amount))
  const bad = filled.some(
    (r, i) => r.name.trim() === '' || cents[i] === null || (cents[i] ?? 0) <= 0,
  )
  const sum = cents.reduce<number>((s, c) => s + (c ?? 0), 0)
  const diff = charge - sum
  const ready = !bad && filled.length > 0
  const uncategorised = filled.filter((r) => !r.categoryId).length

  return (
    <section aria-label="What was in the order" className="flex flex-col gap-3">
      <p className={heading}>What was in it</p>
      {rows.map((r, i) => (
        <div
          key={r.key}
          className="flex flex-wrap items-center gap-2 border-b border-border pb-3 last:border-0 last:pb-0"
        >
          <input
            className={`${input} min-w-0 flex-1 basis-40`}
            aria-label={`Item ${i + 1} name`}
            placeholder="Item"
            maxLength={300}
            value={r.name}
            onChange={(e) => patch(r.key, { name: e.target.value })}
          />
          <input
            className={`${input} w-24 tabular-nums`}
            inputMode="decimal"
            aria-label={`Item ${i + 1} amount`}
            placeholder="0.00"
            value={r.amount}
            onChange={(e) => patch(r.key, { amount: e.target.value })}
          />
          <CategorySelect
            label={`Item ${i + 1} category`}
            value={r.categoryId}
            onChange={(id) => patch(r.key, { categoryId: id })}
          />
        </div>
      ))}
      <p role="status" className="text-sm tabular-nums text-ink-muted">
        {bad
          ? 'Give each item a name and an amount like 12.50.'
          : filled.length === 0
            ? `The charge is ${formatMoney(charge, { sign: 'abs' })}.`
            : diff === 0
              ? 'The items add up to the charge.'
              : `${formatMoney(Math.abs(diff), { sign: 'abs' })} ${diff > 0 ? 'of shipping, tax or fees is not itemised' : 'less was charged than the items add up to'}; it is spread over the items in proportion.`}
      </p>
      {ready && uncategorised > 0 && (
        <p className="text-sm text-ink-muted">Parts without a category stay in Review.</p>
      )}
      <ErrorLine error={save.error} />
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          className={btn}
          onClick={() => {
            setRows((rs) => [...rs, { key: next, name: '', amount: '', categoryId: '' }])
            setNext(next + 1)
          }}
        >
          Add an item
        </button>
        <button
          type="button"
          className={btnPrimary}
          disabled={!ready || save.isPending}
          onClick={() =>
            save
              .mutateAsync({
                txnId: txn.id,
                order: {
                  merchant: txn.merchant,
                  orderRef: `manual-${txn.id}`,
                  orderedOn: txn.postedOn,
                  totalCents: charge,
                  items: filled.map((r, i) => ({
                    name: r.name.trim(),
                    quantity: 1,
                    totalCents: cents[i] as number,
                    categoryId: r.categoryId || undefined,
                  })),
                },
              })
              .then(onClose, noop)
          }
        >
          Split charge
        </button>
        <button type="button" className={btn} onClick={onClose}>
          Cancel
        </button>
      </div>
    </section>
  )
}
