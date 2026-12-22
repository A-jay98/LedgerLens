import type { Account } from '../../api/hooks/accounts'
import type { Import } from '../../api/hooks/imports'
import { formatMoney } from '../../lib/money'

/** A balance as a person reads it: cards say owed, accounts carry a true minus. */
export function balanceText(cents: number, kind?: Account['kind']): string {
  if (kind !== 'credit') return formatMoney(cents, { sign: 'signed' })
  if (cents < 0) return `${formatMoney(cents, { sign: 'abs' })} owed`
  if (cents > 0) return `${formatMoney(cents, { sign: 'abs' })} in your favour`
  return '$0.00'
}

const dash = '\u2014'

/** opening + activity = computed; against the statement's own closing; the difference. */
export function BalanceSum({ imp, kind }: { imp: Import; kind?: Account['kind'] }) {
  const { openingCents: o, closingCents: c, linesCents: l, diffCents: diff } = imp
  const computed = o !== undefined && l !== undefined ? o + l : undefined
  const balanced = diff === 0 && o !== undefined && c !== undefined
  const row = 'flex items-baseline justify-between gap-3 py-1.5'
  return (
    <section aria-labelledby="sum-h" className="rounded-lg border border-border bg-surface p-4">
      <h2 id="sum-h" className="mb-2 font-serif text-xl font-semibold">
        The balance check
      </h2>
      <dl className="divide-y divide-border text-sm">
        <div className={row}>
          <dt>Opening balance</dt>
          <dd className="tabular-nums">{o === undefined ? dash : balanceText(o, kind)}</dd>
        </div>
        <div className={row}>
          <dt>Activity ({imp.lineCount} lines)</dt>
          <dd className="tabular-nums">
            {l === undefined ? dash : formatMoney(l, { sign: 'signed' })}
          </dd>
        </div>
        <div className={row}>
          <dt>Computed closing</dt>
          <dd className="tabular-nums">
            {computed === undefined ? dash : balanceText(computed, kind)}
          </dd>
        </div>
        <div className={row}>
          <dt>Closing balance on the statement</dt>
          <dd className="tabular-nums">{c === undefined ? dash : balanceText(c, kind)}</dd>
        </div>
        <div className={`${row} font-semibold ${balanced ? 'text-brand' : 'text-danger'}`}>
          <dt>Off by</dt>
          <dd className="tabular-nums" data-testid="off-by">
            {o === undefined || c === undefined
              ? dash
              : balanced
                ? '$0.00 \u2713 balanced'
                : formatMoney(diff ?? 0, { sign: 'abs' })}
          </dd>
        </div>
      </dl>
      <p className="mt-2 text-xs text-ink-muted">
        {imp.balanceSource === 'user'
          ? 'The balances were entered by you.'
          : imp.balanceSource === 'previous'
            ? 'The opening balance was taken from the previous statement of this account.'
            : 'Balances are as printed on the statement.'}
      </p>
    </section>
  )
}
