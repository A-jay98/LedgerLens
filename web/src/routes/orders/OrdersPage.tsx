import { useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import {
  type OrderCharge,
  type OrderState,
  useImportOrders,
  useOrderCharges,
} from '../../api/hooks/orders'
import { useTransaction } from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { Chip } from '../../components/Chip'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Segmented } from '../../components/Segmented'
import { btn, ErrorLine, Loading } from '../../components/ui'
import { shortDate } from '../../lib/dates'
import { ItemiseSheet } from './ItemiseSheet'

function ChargeRow({ c, onOpen }: { c: OrderCharge; onOpen: (c: OrderCharge) => void }) {
  const done = c.matches.some((m) => m.status === 'confirmed')
  const proposed = c.matches.filter((m) => m.status === 'suggested').length
  return (
    <li>
      <button
        type="button"
        onClick={() => onOpen(c)}
        className="flex w-full items-center gap-3 px-1 py-3 text-left hover:bg-surface-2 sm:px-3"
      >
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="truncate font-medium">{c.txn.merchant}</span>
          <span className="flex flex-wrap items-center gap-1.5 text-sm text-ink-muted">
            {shortDate(c.txn.postedOn)}
            {done ? (
              <Chip tone="good" icon="check">
                Split by order
              </Chip>
            ) : proposed > 0 ? (
              <Chip tone="brand" icon="receipt">
                {proposed === 1 ? 'Order found' : `${proposed} orders found`}
              </Chip>
            ) : (
              <Chip icon="pencil">Add items</Chip>
            )}
          </span>
        </span>
        <Amount cents={c.txn.amountCents} className="shrink-0 font-medium" />
      </button>
    </li>
  )
}

/** Online charges, and what was in them. Opened from a transaction with `?txn=<id>` for any shop. */
export function OrdersPage() {
  const [state, setState] = useState<OrderState>('open')
  const list = useOrderCharges(state)
  // Both lists are read so a charge opened from a transaction is found whatever its state.
  const other = useOrderCharges(state === 'open' ? 'matched' : 'open')
  const importer = useImportOrders()
  const file = useRef<HTMLInputElement>(null)
  const [params, setParams] = useSearchParams()
  const [openId, setOpenId] = useState<string | undefined>()
  const linked = useTransaction(params.get('txn') ?? undefined)

  const charges = list.data?.pages.flatMap((p) => p.charges) ?? []
  // A charge opened from a transaction may be from a shop the list does not know.
  const everyCharge = [...charges, ...(other.data?.pages.flatMap((p) => p.charges) ?? [])]
  const wanted = openId ?? linked.data?.id
  const shown: OrderCharge | undefined =
    everyCharge.find((c) => c.txn.id === wanted) ??
    (linked.data && !openId ? { txn: linked.data, matches: [] } : undefined)
  const close = () => {
    setOpenId(undefined)
    if (params.has('txn')) setParams({}, { replace: true })
  }

  return (
    <>
      <PageHeader title="Online orders">
        Split a charge by what was in the order. Shipping and tax are spread over the items.
      </PageHeader>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <Segmented
          label="Charges"
          value={state}
          onChange={setState}
          options={[
            { value: 'open', label: 'To split' },
            { value: 'matched', label: 'Split' },
          ]}
        />
        <input
          ref={file}
          type="file"
          accept=".csv,text/csv"
          className="sr-only"
          aria-label="Amazon order history file"
          onChange={(e) => {
            const f = e.target.files?.[0]
            if (f) importer.mutate(f)
            e.target.value = ''
          }}
        />
        <button
          type="button"
          className={btn}
          disabled={importer.isPending}
          onClick={() => file.current?.click()}
        >
          Import Amazon file
        </button>
      </div>
      <ErrorLine error={importer.error} />
      {importer.data && (
        <p role="status" className="mb-3 text-sm text-ink-muted">
          {importer.data.created} new and {importer.data.updated} refreshed orders;{' '}
          {importer.data.suggested} matches proposed.
        </p>
      )}
      <Loading query={list} />
      <ErrorLine error={list.error} />
      {list.data && charges.length === 0 && (
        <EmptyState
          icon="receipt"
          title={state === 'open' ? 'Nothing to split' : 'Nothing split yet'}
        >
          {state === 'open' ? (
            <>
              Charges from Amazon show up here. For another shop, open the charge in{' '}
              <Link to="/transactions" className="underline">
                Transactions
              </Link>{' '}
              and choose “Split by order…”.
            </>
          ) : (
            'Charges you split by order are listed here.'
          )}
        </EmptyState>
      )}
      {charges.length > 0 && (
        <ul className="m-0 list-none divide-y divide-border rounded-lg border border-border bg-surface p-0">
          {charges.map((c) => (
            <ChargeRow key={c.txn.id} c={c} onOpen={(x) => setOpenId(x.txn.id)} />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <button
          type="button"
          className={`${btn} mt-4`}
          disabled={list.isFetchingNextPage}
          onClick={() => list.fetchNextPage()}
        >
          Load more
        </button>
      )}
      <ItemiseSheet txn={shown?.txn} matches={shown?.matches ?? []} onClose={close} />
    </>
  )
}
