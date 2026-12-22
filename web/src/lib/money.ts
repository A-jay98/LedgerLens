/**
 * Money is int64 cents with the household's sign: out and owed are negative.
 * The UI shows spending as a plain positive number and credits with "+".
 */
const MINUS = '\u2212'

const full = new Intl.NumberFormat('en-CA', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
const whole = new Intl.NumberFormat('en-CA', { maximumFractionDigits: 0 })

function body(cents: number, wholeDollars: boolean): string {
  const abs = Math.abs(cents)
  return wholeDollars ? `$${whole.format(Math.round(abs / 100))}` : `$${full.format(abs / 100)}`
}

export type MoneyOpts = {
  /** Round to whole dollars. */
  whole?: boolean
  /**
   * How to show the sign.
   * - `spend` (default): negatives plain, positives (credits) with "+".
   * - `signed`: true minus for negatives, plain positives (balances, "kept").
   * - `abs`: magnitude only.
   */
  sign?: 'spend' | 'signed' | 'abs'
}

/** Cents (household sign) to "$1,234.56". Zero is never signed. */
export function formatMoney(cents: number, opts: MoneyOpts = {}): string {
  const text = body(cents, opts.whole ?? false)
  const sign = opts.sign ?? 'spend'
  if (cents === 0 || sign === 'abs' || text === '$0') return text
  if (sign === 'signed') return cents < 0 ? MINUS + text : text
  return cents > 0 ? `+${text}` : text
}

/** "$1,235" */
export const formatDollars = (cents: number, opts: Omit<MoneyOpts, 'whole'> = {}) =>
  formatMoney(cents, { ...opts, whole: true })

/** Credits are the only amounts that read as "money in". */
export const isCredit = (cents: number) => cents > 0

/** Dollar text typed by a person ("12.5", "$1,200") to cents; undefined if not an amount. */
export function parseMoney(text: string): number | undefined {
  const t = text.replace(/[\s$,]/g, '').replace(MINUS, '-')
  if (!/^-?\d*\.?\d{0,2}$/.test(t) || t === '' || t === '-' || t === '.') return undefined
  const neg = t.startsWith('-')
  const [d = '0', c = ''] = t.replace('-', '').split('.')
  const cents = Number(d || '0') * 100 + Number(c.padEnd(2, '0'))
  return neg ? -cents : cents
}
