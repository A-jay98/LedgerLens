import { formatMoney, type MoneyOpts } from '../lib/money'

/**
 * Money in the household's sign (out is negative). Spending shows as a plain number;
 * credits get a "+" and the positive colour, so colour is never the only cue.
 * `sign="signed"` shows a true minus instead (balances, "kept").
 */
export function Amount({
  cents,
  whole,
  sign = 'spend',
  className = '',
}: { cents: number; className?: string } & MoneyOpts) {
  const credit = sign === 'spend' && cents > 0
  return (
    <span className={`tabular-nums ${credit ? 'text-positive' : ''} ${className}`}>
      {formatMoney(cents, { whole, sign })}
    </span>
  )
}
