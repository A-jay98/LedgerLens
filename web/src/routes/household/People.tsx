import { useState } from 'react'
import {
  type Person,
  useCreatePerson,
  useDeletePerson,
  usePersons,
  useUpdatePerson,
} from '../../api/hooks/household'
import { Chip } from '../../components/Chip'
import { Icon } from '../../components/Icon'
import { PersonAvatar } from '../../components/PersonAvatar'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, Loading } from '../../components/ui'
import { control, Field, Select } from './fields'

type Editing = { id?: string; name: string } | null

export function People() {
  const persons = usePersons()
  const [editing, setEditing] = useState<Editing>(null)
  const [deleting, setDeleting] = useState<Person | null>(null)
  return (
    <section className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">
          Everyone money can belong to. Someone without a login can still own accounts and spending.
        </p>
        <button
          type="button"
          className={`${btnPrimary} shrink-0 whitespace-nowrap`}
          onClick={() => setEditing({ name: '' })}
        >
          <Icon name="plus" className="mr-1 inline size-4" />
          Add person
        </button>
      </div>
      <Loading query={persons} />
      <ul className={'rounded-lg border border-border bg-surface divide-y divide-border'}>
        {persons.data?.map((p) => (
          <li key={p.id} className="flex items-center gap-3 px-4 py-3">
            <PersonAvatar personId={p.id} className="size-8" />
            <span className="min-w-0 flex-1 truncate font-medium">{p.displayName}</span>
            <Chip tone={p.hasLogin ? 'brand' : 'plain'} icon={p.hasLogin ? 'key' : undefined}>
              {p.hasLogin ? 'Can sign in' : 'No login'}
            </Chip>
            <button
              type="button"
              className={btn}
              aria-label={`Rename ${p.displayName}`}
              onClick={() => setEditing({ id: p.id, name: p.displayName })}
            >
              Rename
            </button>
            {!p.hasLogin && (
              <button
                type="button"
                className={btn}
                aria-label={`Delete ${p.displayName}`}
                onClick={() => setDeleting(p)}
              >
                Delete
              </button>
            )}
          </li>
        ))}
      </ul>
      <Sheet
        open={!!editing}
        onClose={() => setEditing(null)}
        title={editing?.id ? 'Rename person' : 'Add person'}
      >
        {editing && (
          <PersonForm key={editing.id ?? 'new'} initial={editing} onDone={() => setEditing(null)} />
        )}
      </Sheet>
      <Sheet
        open={!!deleting}
        onClose={() => setDeleting(null)}
        title={deleting ? `Delete ${deleting.displayName}` : ''}
      >
        {deleting && (
          <DeleteForm
            key={deleting.id}
            person={deleting}
            others={persons.data?.filter((p) => p.id !== deleting.id) ?? []}
            onDone={() => setDeleting(null)}
          />
        )}
      </Sheet>
    </section>
  )
}

/** Delete a person without a login; whatever they hold moves to the person chosen here. */
function DeleteForm({
  person,
  others,
  onDone,
}: {
  person: Person
  others: Person[]
  onDone: () => void
}) {
  const del = useDeletePerson()
  const inUse = person.accounts > 0 || person.transactions > 0 || person.rules > 0
  const [target, setTarget] = useState('')
  const ready = !inUse || target !== ''
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        del.mutate({ id: person.id, reassignTo: inUse ? target : undefined }, { onSuccess: onDone })
      }}
    >
      {inUse ? (
        <>
          <p className="text-sm text-ink-muted">
            {person.displayName} holds {person.accounts}{' '}
            {person.accounts === 1 ? 'account' : 'accounts'} and has {person.transactions}{' '}
            {person.transactions === 1 ? 'transaction' : 'transactions'}, and is named by{' '}
            {person.rules} {person.rules === 1 ? 'rule' : 'rules'}. Choose who takes them over. This
            can't be undone.
          </p>
          <Field label="Move everything to">
            {(id) => (
              <Select
                id={id}
                value={target}
                onChange={setTarget}
                options={[
                  { value: '', label: 'Choose a person' },
                  ...others.map((o) => ({ value: o.id, label: o.displayName })),
                ]}
              />
            )}
          </Field>
        </>
      ) : (
        <p className="text-sm text-ink-muted">
          {person.displayName} has no accounts or spending. This can't be undone.
        </p>
      )}
      <ErrorLine error={del.error} />
      <div className="flex gap-2">
        <button type="submit" className={btnPrimary} disabled={!ready || del.isPending}>
          Delete {person.displayName}
        </button>
        <button type="button" className={btn} onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  )
}

export function PersonForm({
  initial,
  onDone,
}: {
  initial: { id?: string; name: string }
  onDone: () => void
}) {
  const create = useCreatePerson()
  const update = useUpdatePerson()
  const [name, setName] = useState(initial.name)
  const m = initial.id ? update : create
  const trimmed = name.trim()
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!trimmed) return
        if (initial.id)
          update.mutate({ id: initial.id, displayName: trimmed }, { onSuccess: onDone })
        else create.mutate({ displayName: trimmed }, { onSuccess: onDone })
      }}
    >
      <Field label="Name">
        {(id) => (
          <input
            id={id}
            className={control}
            value={name}
            maxLength={80}
            onChange={(e) => setName(e.target.value)}
          />
        )}
      </Field>
      <ErrorLine error={m.error} />
      <div className="flex gap-2">
        <button type="submit" className={btnPrimary} disabled={!trimmed || m.isPending}>
          Save
        </button>
        <button type="button" className={btn} onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  )
}
