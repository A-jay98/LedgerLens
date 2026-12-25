import { useState } from 'react'
import { PageHeader } from '../../components/EmptyState'
import { input, Loading, Pill, Table, td } from '../../components/ui'
import { when } from '../../lib/format'
import { useAccess, useAudit } from './api'
import { SettingsSection } from './Settings'

export function Audit() {
  const [action, setAction] = useState('')
  const q = useAudit({ action: action || undefined, limit: 200 })
  return (
    <>
      <PageHeader title="Audit">Security events and changes, newest first.</PageHeader>
      <input
        aria-label="Action"
        placeholder="Filter by action, e.g. setting.set"
        value={action}
        onChange={(e) => setAction(e.target.value.trim())}
        className={`${input} mb-4 w-72`}
      />
      <Loading query={q} />
      {q.data &&
        (q.data.length === 0 ? (
          <p className="text-sm text-ink-muted">No events.</p>
        ) : (
          <Table head={['When', 'Who', 'Action', 'Target', 'Change']}>
            {q.data.map((e) => (
              <tr key={e.id}>
                <td className={`${td} whitespace-nowrap`}>{when(e.time)}</td>
                <td className={td}>
                  {e.actorName ?? <span className="text-ink-muted">system</span>}
                </td>
                <td className={`${td} font-mono text-xs`}>{e.action}</td>
                <td className={`${td} font-mono text-xs`}>
                  {e.targetType}
                  {e.targetId && `:${e.targetId}`}
                </td>
                <td className={`${td} font-mono text-xs`}>
                  {e.before !== undefined && <div>{JSON.stringify(e.before)}</div>}
                  {e.after !== undefined && <div>→ {JSON.stringify(e.after)}</div>}
                </td>
              </tr>
            ))}
          </Table>
        ))}
      <div className="mt-8">
        <SettingsSection tab="audit" title="Retention" />
      </div>
    </>
  )
}

export function Access() {
  const [path, setPath] = useState('')
  const [errorsOnly, setErrorsOnly] = useState(false)
  const q = useAccess({
    path: path || undefined,
    minStatus: errorsOnly ? 400 : undefined,
    limit: 200,
  })
  return (
    <>
      <PageHeader title="Access">Every API request, newest first.</PageHeader>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <input
          aria-label="Path"
          placeholder="Filter by path"
          value={path}
          onChange={(e) => setPath(e.target.value)}
          className={`${input} w-64`}
        />
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={errorsOnly}
            onChange={(e) => setErrorsOnly(e.target.checked)}
          />
          Errors only
        </label>
      </div>
      <Loading query={q} />
      {q.data &&
        (q.data.length === 0 ? (
          <p className="text-sm text-ink-muted">No requests match.</p>
        ) : (
          <Table head={['When', 'Request', 'Status', 'Time', 'IP']}>
            {q.data.map((r) => (
              <tr key={r.id}>
                <td className={`${td} whitespace-nowrap`}>{when(r.time)}</td>
                <td className={`${td} font-mono text-xs`}>
                  {r.method} {r.path}
                </td>
                <td className={td}>
                  <Pill tone={r.status >= 500 ? 'bad' : r.status >= 400 ? 'warn' : 'idle'}>
                    {r.status}
                  </Pill>
                </td>
                <td className={td}>{r.durationMs} ms</td>
                <td className={`${td} font-mono text-xs`}>{r.ip}</td>
              </tr>
            ))}
          </Table>
        ))}
      <div className="mt-8">
        <SettingsSection tab="access" title="Retention" />
      </div>
    </>
  )
}
