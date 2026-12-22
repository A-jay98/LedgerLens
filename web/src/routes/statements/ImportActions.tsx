import { type FormEvent, useState } from 'react'
import type { Account } from '../../api/hooks/accounts'
import {
  type Import,
  useDiscardImport,
  useForceImport,
  useResolveImport,
  useRetryImport,
} from '../../api/hooks/imports'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input } from '../../components/ui'
import { formatMoney, parseMoney } from '../../lib/money'

const box = 'flex flex-col gap-3 rounded-lg border border-border bg-surface p-4'

/** Which account is it? Cards and accounts both file under one. */
export function AccountPicker({
  imp,
  accounts,
  suggestedId,
}: {
  imp: Import
  accounts: Account[]
  /** The likely account, pre-selected so confirming is one tap. Never applied by itself. */
  suggestedId?: string
}) {
  const resolve = useResolveImport()
  const [id, setId] = useState(imp.accountId ?? suggestedId ?? '')
  const live = accounts.filter((a) => !a.archived)
  return (
    <form
      className={box}
      onSubmit={(e) => {
        e.preventDefault()
        if (id) resolve.mutate({ id: imp.id, accountId: id })
      }}
    >
      <h2 className="font-serif text-xl font-semibold">Account</h2>
      <label className="flex flex-col gap-1 text-sm">
        <span>
          Which account is this statement for?
          {suggestedId && !imp.accountId && ' Check that the one chosen is right.'}
        </span>
        <select className={input} value={id} onChange={(e) => setId(e.target.value)}>
          <option value="">Choose an account…</option>
          {live.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
              {a.last4 ? ` ··${a.last4}` : ''}
            </option>
          ))}
        </select>
      </label>
      <div>
        <button type="submit" className={btnPrimary} disabled={!id || resolve.isPending}>
          File under this account
        </button>
      </div>
      <ErrorLine error={resolve.error} />
    </form>
  )
}

/** Shows a stored balance the way it is typed: owed amounts as positive numbers on cards. */
const fmtPlain = (c: number) => (c < 0 ? '-' : '') + (Math.abs(c) / 100).toFixed(2)
const toField = (cents: number | undefined, card: boolean) =>
  cents === undefined ? '' : fmtPlain(card ? -cents : cents)

/** Opening and closing balance entry. For a card the person types what they owe. */
export function BalanceForm({ imp, kind }: { imp: Import; kind?: Account['kind'] }) {
  const resolve = useResolveImport()
  const card = kind === 'credit'
  const [opening, setOpening] = useState(toField(imp.openingCents, card))
  const [closing, setClosing] = useState(toField(imp.closingCents, card))
  const [err, setErr] = useState('')
  const noun = card ? 'Amount owed' : 'Balance'

  function submit(e: FormEvent) {
    e.preventDefault()
    const o = parseMoney(opening)
    const c = parseMoney(closing)
    if (o === undefined || c === undefined) {
      setErr('Enter both amounts as numbers, for example 1,234.56.')
      return
    }
    setErr('')
    resolve.mutate({ id: imp.id, openingCents: card ? -o : o, closingCents: card ? -c : c })
  }
  return (
    <form className={box} onSubmit={submit}>
      <h2 className="font-serif text-xl font-semibold">Balances</h2>
      <p className="text-sm text-ink-muted">
        Copy these from your statement.{' '}
        {card
          ? 'For a card, enter the amount you owed, as a positive number.'
          : 'A negative balance (overdrawn) starts with a minus.'}
      </p>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="flex flex-col gap-1 text-sm">
          {noun} at the start of the statement
          <input
            className={input}
            inputMode="decimal"
            value={opening}
            onChange={(e) => setOpening(e.target.value)}
          />
        </label>
        <label className="flex flex-col gap-1 text-sm">
          {noun} at the end of the statement
          <input
            className={input}
            inputMode="decimal"
            value={closing}
            onChange={(e) => setClosing(e.target.value)}
          />
        </label>
      </div>
      {err && (
        <p role="alert" className="text-sm text-danger">
          {err}
        </p>
      )}
      <div>
        <button type="submit" className={btnPrimary} disabled={resolve.isPending}>
          Check again with these balances
        </button>
      </div>
      <ErrorLine error={resolve.error} />
    </form>
  )
}

export function FlipBar({
  imp,
  flipped,
  suspects,
  lineCents,
  onSelect,
}: {
  imp: Import
  flipped: Set<number>
  suspects: number[]
  lineCents: Map<number, number>
  onSelect: (lines: number[]) => void
}) {
  const resolve = useResolveImport()
  const sum = [...flipped].reduce((s, n) => s + (lineCents.get(n) ?? 0), 0)
  // Flipping a line of amount a moves the activity by -2a.
  const after = (imp.diffCents ?? 0) - 2 * sum
  return (
    <div className={box}>
      <h2 className="font-serif text-xl font-semibold">Wrong sign on a line?</h2>
      <p className="text-sm text-ink-muted">
        A purchase read as a credit (or the reverse) throws the total off.{' '}
        {suspects.length
          ? 'The lines marked below match the difference; flipping them may fix it.'
          : 'Tick “Flip sign” on a line below, then re-check.'}
      </p>
      {flipped.size > 0 && (
        <p className="text-sm" aria-live="polite">
          After flipping {flipped.size} {flipped.size === 1 ? 'line' : 'lines'} it would be{' '}
          {after === 0 ? (
            <strong className="text-brand">balanced</strong>
          ) : (
            <strong className="text-danger">off by {formatMoney(after, { sign: 'abs' })}</strong>
          )}
          .
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        {suspects.length > 0 && (
          <button type="button" className={btn} onClick={() => onSelect(suspects)}>
            Select the{' '}
            {suspects.length === 1 ? 'matching line' : `${suspects.length} matching lines`}
          </button>
        )}
        <button
          type="button"
          className={btnPrimary}
          disabled={!flipped.size || resolve.isPending}
          onClick={() =>
            resolve.mutate(
              { id: imp.id, flipLines: [...flipped] },
              { onSuccess: () => onSelect([]) },
            )
          }
        >
          Flip {flipped.size || ''} and re-check
        </button>
      </div>
      <ErrorLine error={resolve.error} />
    </div>
  )
}

export function OverlapBox({ imp }: { imp: Import }) {
  const resolve = useResolveImport()
  return (
    <div className={box}>
      <h2 className="font-serif text-xl font-semibold">Overlapping period</h2>
      <p className="text-sm text-ink-muted">
        Lines already in your ledger are skipped, never doubled. Confirm only if this is a corrected
        or wider copy of a statement you imported.
      </p>
      <div>
        <button
          type="button"
          className={btnPrimary}
          disabled={resolve.isPending}
          onClick={() => resolve.mutate({ id: imp.id, allowOverlap: true })}
        >
          Import anyway
        </button>
      </div>
      <ErrorLine error={resolve.error} />
    </div>
  )
}

/** Admin only: commit an unbalanced import with a reason that is kept in the audit trail. */
export function ForceSheet({ imp, onClose }: { imp: Import; onClose: () => void }) {
  const force = useForceImport()
  const [reason, setReason] = useState('')
  const ok = reason.trim().length >= 3
  return (
    <Sheet open onClose={onClose} title="Import it anyway">
      <p className="text-sm text-ink-muted">
        This adds the lines to the ledger even though they are off by{' '}
        <strong>{formatMoney(imp.diffCents ?? 0, { sign: 'abs' })}</strong>. Your reason and the
        difference are kept in the audit trail.
      </p>
      <label className="flex flex-col gap-1 text-sm">
        Reason
        <textarea
          className="min-h-20 rounded-md border border-border-strong bg-bg p-2 text-sm"
          value={reason}
          maxLength={500}
          onChange={(e) => setReason(e.target.value)}
        />
      </label>
      <ErrorLine error={force.error} />
      <div className="flex gap-2">
        <button
          type="button"
          className={btnPrimary}
          disabled={!ok || force.isPending}
          onClick={() =>
            force.mutate({ id: imp.id, reason: reason.trim() }, { onSuccess: onClose })
          }
        >
          Import with this reason
        </button>
        <button type="button" className={btn} onClick={onClose}>
          Cancel
        </button>
      </div>
    </Sheet>
  )
}

export function DiscardSheet({
  imp,
  onClose,
  onDone,
}: {
  imp: Import
  onClose: () => void
  onDone: () => void
}) {
  const discard = useDiscardImport()
  return (
    <Sheet open onClose={onClose} title="Discard this import?">
      <p className="text-sm text-ink-muted">
        {imp.status === 'committed'
          ? `The ${imp.newCount} transactions it added are removed from your ledger. `
          : 'Nothing is in your ledger from it. '}
        The original file is kept, and you can read it again later.
      </p>
      <ErrorLine error={discard.error} />
      <div className="flex gap-2">
        <button
          type="button"
          className="h-9 rounded-md bg-danger px-3 text-sm font-medium text-white disabled:opacity-50"
          disabled={discard.isPending}
          onClick={() => discard.mutate(imp.id, { onSuccess: onDone })}
        >
          Discard
        </button>
        <button type="button" className={btn} onClick={onClose}>
          Keep it
        </button>
      </div>
    </Sheet>
  )
}

export function RetryButton({ imp, onNew }: { imp: Import; onNew: (id: string) => void }) {
  const retry = useRetryImport()
  const warn = imp.status === 'needs_input' || imp.status === 'unbalanced'
  return (
    <>
      <button
        type="button"
        className={btn}
        disabled={retry.isPending}
        onClick={() => retry.mutate(imp.id, { onSuccess: (r) => onNew(r.id) })}
      >
        Read again
      </button>
      {warn && (
        <span className="basis-full text-xs text-ink-muted">
          &ldquo;Read again&rdquo; reads the file from scratch and forgets any balances, account or
          flipped signs you entered.
        </span>
      )}
      <ErrorLine error={retry.error} />
    </>
  )
}
