import { useState } from 'react'
import { useCategoryIndex } from '../../api/hooks/categories'
import { type Txn, useSplitTransaction } from '../../api/hooks/transactions'
import { btn, btnPrimary, ErrorLine, input } from '../../components/ui'
import { formatMoney, parseMoney } from '../../lib/money'

type Row = { key: number; amount: string; categoryId: string; label: string }

const toText = (cents: number) => (Math.abs(cents) / 100).toFixed(2)

/**
 * Splits a transaction into parts that must add up to it. Amounts are typed as plain
 * positive numbers; the transaction's sign is applied on save. Shows what is left over.
 */
export function SplitEditor({
  txn,
  onSaved,
  onCancel,
}: {
  txn: Txn
  onSaved: (t: Txn) => void
  onCancel: () => void
}) {
  const { index } = useCategoryIndex()
  const save = useSplitTransaction()
  const sign = txn.amountCents < 0 ? -1 : 1
  const total = Math.abs(txn.amountCents)
  const [next, setNext] = useState(10)
  const [rows, setRows] = useState<Row[]>(() =>
    txn.splits.length > 0
      ? txn.splits.map((s, i) => ({
          key: i,
          amount: toText(s.amountCents),
          categoryId: s.categoryId ?? '',
          label: s.label,
        }))
      : [
          { key: 0, amount: '', categoryId: txn.categoryId ?? '', label: '' },
          { key: 1, amount: '', categoryId: '', label: '' },
        ],
  )

  const cents = rows.map((r) => (r.amount.trim() === '' ? 0 : (parseMoney(r.amount) ?? Number.NaN)))
  const bad = cents.some((c) => Number.isNaN(c) || c < 0)
  const used = cents.reduce((s, c) => (Number.isNaN(c) ? s : s + c), 0)
  const left = total - used
  const complete = !bad && left === 0 && rows.length >= 2 && cents.every((c) => c > 0)
  const patch = (key: number, p: Partial<Row>) =>
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...p } : r)))

  const options = [...index.byId.values()]
    .filter((c) => !c.archived)
    .map((c) => ({ id: c.id, path: index.path(c.id) }))
    .sort((a, b) => a.path.localeCompare(b.path))

  const submit = (splits: { amountCents: number; categoryId?: string; label?: string }[]) =>
    save.mutate({ id: txn.id, splits }, { onSuccess: onSaved })

  return (
    <section aria-label="Split" className="flex flex-col gap-3">
      <p className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
        Split {formatMoney(total, { sign: 'abs' })}
      </p>
      {rows.map((r, i) => (
        <div key={r.key} className="flex flex-wrap items-center gap-2">
          <input
            className={`${input} w-28 tabular-nums`}
            inputMode="decimal"
            aria-label={`Part ${i + 1} amount`}
            placeholder="0.00"
            value={r.amount}
            onChange={(e) => patch(r.key, { amount: e.target.value })}
          />
          <select
            className={`${input} min-w-0 flex-1`}
            aria-label={`Part ${i + 1} category`}
            value={r.categoryId}
            onChange={(e) => patch(r.key, { categoryId: e.target.value })}
          >
            <option value="">No category</option>
            {options.map((o) => (
              <option key={o.id} value={o.id}>
                {o.path}
              </option>
            ))}
          </select>
          <input
            className={`${input} w-full sm:w-40`}
            aria-label={`Part ${i + 1} label`}
            placeholder="Label (optional)"
            maxLength={200}
            value={r.label}
            onChange={(e) => patch(r.key, { label: e.target.value })}
          />
          {rows.length > 2 && (
            <button
              type="button"
              className="min-h-9 text-sm text-ink-muted underline"
              onClick={() => setRows((rs) => rs.filter((x) => x.key !== r.key))}
            >
              Remove part {i + 1}
            </button>
          )}
        </div>
      ))}
      <p
        role="status"
        className={`text-sm tabular-nums ${left === 0 && !bad ? 'text-brand' : left < 0 ? 'text-danger' : 'text-ink-muted'}`}
      >
        {bad
          ? 'Enter each amount as a plain number, like 12.50.'
          : left === 0
            ? 'The parts add up.'
            : left > 0
              ? `${formatMoney(left, { sign: 'abs' })} left to place`
              : `${formatMoney(-left, { sign: 'abs' })} too much`}
      </p>
      <ErrorLine error={save.error} />
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          className={btn}
          onClick={() => {
            setRows((rs) => [
              ...rs,
              { key: next, amount: left > 0 ? toText(left) : '', categoryId: '', label: '' },
            ])
            setNext(next + 1)
          }}
        >
          Add a part
        </button>
        <button
          type="button"
          className={btnPrimary}
          disabled={!complete || save.isPending}
          onClick={() =>
            submit(
              rows.map((r, i) => ({
                amountCents: sign * (cents[i] as number),
                categoryId: r.categoryId || undefined,
                label: r.label.trim() || undefined,
              })),
            )
          }
        >
          Save split
        </button>
        {txn.splits.length > 0 && (
          <button
            type="button"
            className={btn}
            disabled={save.isPending}
            onClick={() => submit([])}
          >
            Remove split
          </button>
        )}
        <button type="button" className={btn} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </section>
  )
}
