import { PageHeader } from '../../components/EmptyState'
import { btn, ErrorLine, Loading, Pill, Table, td } from '../../components/ui'
import { when } from '../../lib/format'
import { type AdminUser, useAddMember, useAdminUsers, useRevokeSessions } from './api'

function Row({ u }: { u: AdminUser }) {
  const add = useAddMember()
  const revoke = useRevokeSessions()
  return (
    <tr>
      <td className={td}>
        {u.displayName}
        <div className="text-xs text-ink-muted">{u.email}</div>
        <ErrorLine error={add.error ?? revoke.error} />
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
          <button
            type="button"
            className={btn}
            disabled={add.isPending}
            onClick={() => add.mutate({ id: u.id, role: 'member' })}
          >
            Add to household
          </button>
        )}{' '}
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
        people to the household and end sessions.
      </PageHeader>
      <Loading query={q} />
      {q.data && (
        <Table head={['User', 'Status', 'Sessions', 'Last sign-in', '']}>
          {q.data.map((u) => (
            <Row key={u.id} u={u} />
          ))}
        </Table>
      )}
    </>
  )
}
