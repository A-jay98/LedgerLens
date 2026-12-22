import { useState } from 'react'
import { type Place, type PlaceFilter, useNamePlace, usePlaces } from '../../api/hooks/places'
import { Amount } from '../../components/Amount'
import { CategoryPicker } from '../../components/CategoryPicker'
import { CategoryPill } from '../../components/CategoryPill'
import { EmptyState } from '../../components/EmptyState'
import { Segmented } from '../../components/Segmented'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input, Loading } from '../../components/ui'
import { shortDate } from '../../lib/dates'

/**
 * Merchants as the household sees them. Statement descriptors the app could not read into a name
 * ("SQ *XK77 LTD TORONTO") are listed first; naming one, or giving two the same name, groups them.
 */
export function Places() {
  const [filter, setFilter] = useState<PlaceFilter>('unnamed')
  const [q, setQ] = useState('')
  const [open, setOpen] = useState<Place>()
  const places = usePlaces(filter, q.trim())

  return (
    <section aria-label="Places" className="flex flex-col gap-4">
      <p className="text-sm text-ink-muted">
        Name a place once and every past and future charge with that descriptor uses it. Give two
        descriptors the same name and they are treated as one place.
      </p>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented<PlaceFilter>
          label="Show"
          value={filter}
          onChange={setFilter}
          options={[
            { value: 'unnamed', label: 'To name' },
            { value: 'named', label: 'Named' },
            { value: 'all', label: 'All' },
          ]}
        />
        <input
          className={`${input} min-w-0 flex-1`}
          type="search"
          aria-label="Search places"
          placeholder="Search"
          value={q}
          maxLength={100}
          onChange={(e) => setQ(e.target.value)}
        />
      </div>
      <Loading query={places} />
      {places.data?.length === 0 && (
        <EmptyState icon="inbox" title={filter === 'unnamed' ? 'Nothing to name' : 'No places'}>
          {filter === 'unnamed'
            ? 'Every place has a name you chose. New ones show up here after an import.'
            : 'Nothing matches.'}
        </EmptyState>
      )}
      <ul className="m-0 flex list-none flex-col divide-y divide-border rounded-md border border-border bg-surface p-0">
        {places.data?.map((p) => (
          <li key={p.id}>
            <button
              type="button"
              className="flex w-full items-center gap-3 p-3 text-left hover:bg-surface-2"
              onClick={() => setOpen(p)}
            >
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{p.name}</span>
                <span className="block truncate font-mono text-xs text-ink-muted">{p.sample}</span>
                <span className="block text-xs text-ink-muted">
                  {p.txnCount} {p.txnCount === 1 ? 'charge' : 'charges'}
                  {p.lastOn ? ` · last ${shortDate(p.lastOn)}` : ''}
                  {p.aliasCount > 0 ? ` · ${p.aliasCount + 1} descriptors` : ''}
                </span>
              </span>
              <span className="flex flex-col items-end gap-1">
                {p.spentCents > 0 && <Amount cents={-p.spentCents} />}
                <CategoryPill categoryId={p.categoryId} />
              </span>
            </button>
          </li>
        ))}
      </ul>
      <Sheet open={!!open} onClose={() => setOpen(undefined)} title="Name this place">
        {open && <PlaceForm key={open.id} place={open} onClose={() => setOpen(undefined)} />}
      </Sheet>
    </section>
  )
}

function PlaceForm({ place, onClose }: { place: Place; onClose: () => void }) {
  const save = useNamePlace()
  const [name, setName] = useState(place.name)
  const [category, setCategory] = useState(place.categoryId)
  const categoryChanged = category !== undefined && category !== place.categoryId
  // An unnamed place whose guessed name is right can be confirmed as it is.
  const ready =
    name.trim().length > 0 && (!place.named || name.trim() !== place.name || categoryChanged)

  return (
    <>
      <pre className="m-0 whitespace-pre-wrap break-words rounded-md bg-surface-2 p-2 font-mono text-xs">
        {place.sample}
      </pre>
      <label className="flex flex-col gap-1 text-sm">
        <span className="text-xs font-semibold uppercase tracking-wide text-ink-muted">Name</span>
        <input
          className={`${input} w-full`}
          aria-label="Name"
          value={name}
          maxLength={80}
          placeholder="e.g. Joe's Coffee"
          onChange={(e) => setName(e.target.value)}
        />
        <span className="text-ink-muted">
          A name another place already has joins the two. This name is never sent to an LLM.
        </span>
      </label>
      <CategoryPicker value={category} onChange={setCategory} kind="spend" />
      <ErrorLine error={save.error} />
      <div className="flex gap-2">
        <button
          type="button"
          className={btnPrimary}
          disabled={!ready || save.isPending}
          onClick={() =>
            save.mutate(
              {
                id: place.id,
                name: name.trim(),
                categoryId: categoryChanged ? category : undefined,
              },
              { onSuccess: onClose },
            )
          }
        >
          Save
        </button>
        <button type="button" className={btn} onClick={onClose}>
          Cancel
        </button>
      </div>
    </>
  )
}
