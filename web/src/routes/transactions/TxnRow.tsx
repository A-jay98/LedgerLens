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
export function TxnRow({ txn, onOpen }: { txn: Txn; onOpen: (t: Txn) => void }) {
  const moves = txn.kind === 'transfer' || txn.kind === 'card_payment'
  // A suggestion that is not yet the category shows dashed.
  const shown = txn.categoryId ?? txn.suggestedCategoryId
  const pending = txn.review !== undefined && shown !== undefined
  const split = txn.splits.length > 0
  return (
    <li>
      <button
        type="button"
        onClick={() => onOpen(txn)}
        className="flex w-full items-center gap-3 px-1 py-3 text-left hover:bg-surface-2 sm:px-3"
      >
        <PersonAvatar personId={txn.personId} className="size-7" />
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="truncate font-medium">{txn.merchant}</span>
          <span className="flex flex-wrap items-center gap-1.5">
            {moves ? (
              <Chip icon="repeat">{KIND_NOTE[txn.kind]}</Chip>
            ) : split ? (
              <Chip icon="dots">Split in {txn.splits.length}</Chip>
            ) : (
              <CategoryPill categoryId={shown} suggested={pending} />
            )}
            {!moves && !split && KIND_NOTE[txn.kind] && <Chip>{KIND_NOTE[txn.kind]}</Chip>}
            {txn.review && (
              <Chip tone="warn" icon="alert">
                {REASON_LABEL[txn.review]}
              </Chip>
            )}
            {txn.note && <span className="sr-only">Has a note</span>}
          </span>
        </span>
        <Amount cents={txn.amountCents} className="shrink-0 font-medium" />
      </button>
    </li>
  )
}
