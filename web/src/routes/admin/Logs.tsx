import { useState } from 'react'
import { PageHeader } from '../../components/EmptyState'
import { btn, input, Loading, Pill, Table, td } from '../../components/ui'
import { type LogLevel, useLogs } from './api'
import { SettingsSection } from './Settings'

const LEVELS: LogLevel[] = ['debug', 'info', 'warn', 'error']
const TONE = { debug: 'idle', info: 'idle', warn: 'warn', error: 'bad' } as const

export function Logs() {
  const [minLevel, setMinLevel] = useState<LogLevel>('info')
  const [q, setQ] = useState('')
  const [requestId, setRequestId] = useState('')
  const [live, setLive] = useState(true)
  const [open, setOpen] = useState<number | null>(null)
  const logs = useLogs(
    { minLevel, q: q || undefined, requestId: requestId || undefined, limit: 200 },
    live,
  )
  return (
    <>
      <PageHeader title="Logs">Application log, newest first.</PageHeader>
      <div className="mb-6">
        <SettingsSection tab="logs" title="Logging settings" />
      </div>
      <div className="mb-4 flex flex-wrap items-center gap-2">
        <select
          aria-label="Minimum level"
          value={minLevel}
          onChange={(e) => setMinLevel(e.target.value as LogLevel)}
          className={input}
        >
          {LEVELS.map((l) => (
            <option key={l} value={l}>
              {l} and above
            </option>
          ))}
        </select>
        <input
          aria-label="Search text"
          placeholder="Search message or fields"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          className={`${input} w-64`}
        />
        <input
          aria-label="Request id"
          placeholder="Request id"
          value={requestId}
          onChange={(e) => setRequestId(e.target.value)}
          className={`${input} w-40`}
        />
        <button type="button" aria-pressed={live} onClick={() => setLive(!live)} className={btn}>
          {live ? 'Live: on' : 'Live: off'}
        </button>
      </div>
      <Loading query={logs} />
      {logs.data &&
        (logs.data.length === 0 ? (
          <p className="text-sm text-ink-muted">No log lines match.</p>
        ) : (
          <Table head={['Time', 'Level', 'Message']}>
            {logs.data.map((l) => (
              <tr
                key={l.id}
                className="cursor-pointer"
                onClick={() => setOpen(open === l.id ? null : l.id)}
              >
                <td className={`${td} whitespace-nowrap font-mono text-xs`}>
                  {new Date(l.time).toLocaleTimeString()}
                </td>
                <td className={td}>
                  <Pill tone={TONE[l.level]}>{l.level}</Pill>
                </td>
                <td className={td}>
                  {l.msg}
                  {open === l.id && (
                    <pre className="mt-2 overflow-x-auto rounded-md bg-surface-2 p-2 font-mono text-xs">
                      {JSON.stringify(
                        { ...l.attrs, requestId: l.requestId, userId: l.userId },
                        null,
                        2,
                      )}
                    </pre>
                  )}
                </td>
              </tr>
            ))}
          </Table>
        ))}
    </>
  )
}
