import { useState } from 'react'
import { usePersons } from '../../api/hooks/household'
import { PageHeader } from '../../components/EmptyState'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, Loading, Pill, Table, td } from '../../components/ui'
import { when } from '../../lib/format'
import { control, Field, Select } from '../household/fields'
import {
  type AdminUser,
  useAddMember,
  useAdminUsers,
  useRemoveMember,
  useRevokeSessions,
} from './api'
import { SettingsSection } from './Settings'

const NEW_PERSON = ''

/** Pick who a waiting login is: an existing person without a login, or a new one. */
function AddForm({ user, onDone }: { user: AdminUser; onDone: () => void }) {
  const persons = usePersons()
  const add = useAddMember()
  const [personId, setPersonId] = useState(NEW_PERSON)
  const [role, setRole] = useState<'member' | 'owner'>('member')
  const free = persons.data?.filter((p) => !p.hasLogin) ?? []
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        add.mutate({ id: user.id, role, personId: personId || undefined }, { onSuccess: onDone })
      }}
    >
      <Field label="This login is" hint="Linking keeps that person's accounts and spending.">
        {(id) => (
          <Select
            id={id}
            value={personId}
            onChange={setPersonId}
            options={[
              { value: NEW_PERSON, label: `New person (${user.displayName})` },
              ...free.map((p) => ({ value: p.id, label: p.displayName })),
            ]}
          />
        )}
      </Field>
      <Field label="Role">
        {(id) => (
          <select
            id={id}
            className={control}
            value={role}
            onChange={(e) => setRole(e.target.value as 'member' | 'owner')}
          >
            <option value="member">Member</option>
            <option value="owner">Owner</option>
          </select>
        )}
      </Field>
      <ErrorLine error={add.error} />
      <div className="flex gap-2">
        <button type="submit" className={btnPrimary} disabled={add.isPending || persons.isPending}>
          Add to household
        </button>
        <button type="button" className={btn} onClick={onDone}>
          Cancel
        </button>
      </div>
    </form>
  )
}

function Row({ u }: { u: AdminUser }) {
  const [adding, setAdding] = useState(false)
  const remove = useRemoveMember()
  const revoke = useRevokeSessions()
  return (
    <tr>
      <td className={td}>
        {u.displayName}
        <div className="text-xs text-ink-muted">{u.email}</div>
        <ErrorLine error={remove.error ?? revoke.error} />
      </td>
      <td className={td}>
        <div className="flex flex-wrap gap-1">
          {u.isAdmin && <Pill tone="ok">admin</Pill>}
          {u.pending ? <Pill tone="warn">waiting</Pill> : <Pill>{u.householdRole}</Pill>}
          {u.status === 'disabled' && <Pill tone="bad">disabled</Pill>}
        </div>
      </td>
      <td className={td}>{u.activeSessions}</td>
      <td className={`${td} whitespace-nowrap`}>{u.lastLoginAt ? when(u.lastLoginAt) : 'never'}</td>
      <td className={`${td} whitespace-nowrap`}>
        {u.pending && u.status === 'active' && (
          <button type="button" className={btn} onClick={() => setAdding(true)}>
            Add to household
          </button>
        )}{' '}
        {!u.pending && (
          <>
            <button
              type="button"
              className={btn}
              disabled={remove.isPending}
              onClick={() => {
                if (
                  window.confirm(
                    `Remove ${u.displayName} from the household? They are signed out and lose access. Their person, accounts and spending stay.`,
                  )
                )
                  remove.mutate(u.id)
              }}
            >
              Remove from household
            </button>{' '}
          </>
        )}
        <button
          type="button"
          className={btn}
          disabled={revoke.isPending || u.activeSessions === 0}
          onClick={() => {
            if (window.confirm(`Sign ${u.displayName} out everywhere?`)) revoke.mutate(u.id)
          }}
        >
          Sign out everywhere
        </button>
        <Sheet open={adding} onClose={() => setAdding(false)} title={`Add ${u.displayName}`}>
          {adding && <AddForm user={u} onDone={() => setAdding(false)} />}
        </Sheet>
      </td>
    </tr>
  )
}

export function Users() {
  const q = useAdminUsers()
  return (
    <>
      <PageHeader title="Users">
        Everyone who has signed in. Access comes from the identity provider's groups; here you add
        people to the household (or link them to someone already listed) and end sessions.
      </PageHeader>
      <Loading query={q} />
      {q.data && (
        <Table head={['User', 'Status', 'Sessions', 'Last sign-in', '']}>
          {q.data.map((u) => (
            <Row key={u.id} u={u} />
          ))}
        </Table>
      )}
      <div className="mt-8">
        <SettingsSection tab="users" title="Sign-in and sessions" />
      </div>
    </>
  )
}
