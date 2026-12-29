import type { ReactNode } from 'react'
import type { Txn } from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { CategoryPill } from '../../components/CategoryPill'
import { Chip } from '../../components/Chip'
import { PersonAvatar } from '../../components/PersonAvatar'

export const REASON_LABEL = {
  new_merchant: 'New merchant',
  unsure: 'Unsure',
  person: 'Who?',
  money_in: 'Money in',
} as const

const KIND_NOTE: Partial<Record<Txn['kind'], string>> = {
  transfer: 'Transfer',
  card_payment: 'Card payment',
  refund: 'Refund',
}

/** One transaction as a button that opens the edit sheet. */
export function TxnRow({
  txn,
  onOpen,
  who,
  trailing,
}: {
  txn: Txn
  onOpen: (t: Txn) => void
  /** The person filter: the amount shown is then that person's share. */
  who?: string
  /** Something beside the row, such as a button; it is not part of the row's own button. */
  trailing?: ReactNode
}) {
  const moves = txn.kind === 'transfer' || txn.kind === 'card_payment'
  // A suggestion that is not yet the category shows dashed.
  const shown = txn.categoryId ?? txn.suggestedCategoryId
  const pending = txn.review !== undefined && shown !== undefined
  const split = txn.splits.length > 0
  const estimate = split && txn.splits.every((s) => s.source === 'estimate')
  // Only when the share differs from the whole: shared spending or a split in two people's names.
  const share =
    who && txn.personShareCents !== undefined && txn.personShareCents !== txn.amountCents
      ? txn.personShareCents
      : undefined
  return (
    <li className={trailing ? 'flex items-center gap-2 pr-1 sm:pr-3' : undefined}>
      <button
        type="button"
        onClick={() => onOpen(txn)}
        className="flex min-w-0 flex-1 items-center gap-3 px-1 py-3 text-left hover:bg-surface-2 sm:px-3"
      >
        <PersonAvatar personId={txn.personId} shared={txn.shared} className="size-7" />
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="truncate font-medium">{txn.merchant}</span>
          <span className="flex flex-wrap items-center gap-1.5">
            {moves ? (
              <Chip icon="repeat">{KIND_NOTE[txn.kind]}</Chip>
            ) : split ? (
              <Chip icon="dots" tone={estimate ? 'warn' : 'plain'}>
                {estimate
                  ? `Estimate · ${txn.splits.length} parts`
                  : `Split in ${txn.splits.length}`}
              </Chip>
            ) : (
              <CategoryPill categoryId={shown} suggested={pending} />
            )}
            {!moves && !split && KIND_NOTE[txn.kind] && <Chip>{KIND_NOTE[txn.kind]}</Chip>}
            {txn.categorySource === 'llm' && !txn.review && !split && (
              <Chip icon="spark">Filed for you</Chip>
            )}
            {txn.review && (
              <Chip tone="warn" icon="alert">
                {REASON_LABEL[txn.review]}
              </Chip>
            )}
            {txn.shared && <Chip>Shared</Chip>}
            {txn.note && <span className="sr-only">Has a note</span>}
          </span>
        </span>
        {share === undefined ? (
          <Amount cents={txn.amountCents} className="shrink-0 font-medium" />
        ) : (
          <span className="flex shrink-0 flex-col items-end">
            <Amount cents={share} className="font-medium" />
            <span className="text-xs text-ink-muted">
              their share of <Amount cents={txn.amountCents} />
            </span>
          </span>
        )}
      </button>
      {trailing}
    </li>
  )
}
