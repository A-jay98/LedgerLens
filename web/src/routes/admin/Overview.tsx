import { PageHeader } from '../../components/EmptyState'
import { card, Loading, Pill } from '../../components/ui'
import { bytes, uptime, when } from '../../lib/format'
import { useOverview } from './api'

function Stat({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className={card}>
      <div className="text-xs font-semibold uppercase tracking-wide text-ink-muted">{label}</div>
      <div className="mt-2 text-sm">{children}</div>
    </div>
  )
}

export function Overview() {
  const q = useOverview()
  const o = q.data
  return (
    <>
      <PageHeader title="Overview">The running instance. Refreshes every 15 seconds.</PageHeader>
      <Loading query={q} />
      {o && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <Stat label="Build">
            <div className="font-serif text-2xl font-semibold">{o.version}</div>
            <div className="font-mono text-xs text-ink-muted">
              {o.commit.slice(0, 12) || 'unknown commit'}
            </div>
            <div className="text-ink-muted">
              {o.builtAt ? `built ${when(o.builtAt)}` : 'development build'}
            </div>
            <div className="text-ink-muted">up {uptime(o.startedAt)}</div>
          </Stat>
          <Stat label="Health">
            <ul className="flex flex-col gap-1">
              {Object.entries(o.checks).map(([name, v]) => (
                <li key={name} className="flex items-center justify-between">
                  <span>{name}</span>
                  <Pill tone={v === 'ok' ? 'ok' : 'bad'}>{v}</Pill>
                </li>
              ))}
            </ul>
          </Stat>
          <Stat label="Host">
            {o.dataDisk ? (
              <div>
                Data disk: {bytes(o.dataDisk.freeBytes)} free of {bytes(o.dataDisk.totalBytes)}
              </div>
            ) : (
              <div className="text-ink-muted">Disk usage unavailable</div>
            )}
            <div>
              CPU temperature:{' '}
              {o.cpuTempC === undefined ? (
                <span className="text-ink-muted">not exposed by this host</span>
              ) : (
                `${o.cpuTempC.toFixed(1)} °C`
              )}
            </div>
          </Stat>
          <Stat label="Last 24 hours">
            <div className="flex gap-2">
              <Pill tone={o.problems24h.errors ? 'bad' : 'ok'}>{o.problems24h.errors} errors</Pill>
              <Pill tone={o.problems24h.warnings ? 'warn' : 'ok'}>
                {o.problems24h.warnings} warnings
              </Pill>
            </div>
          </Stat>
          <Stat label="Jobs">
            {Object.keys(o.jobs).length === 0 ? (
              <span className="text-ink-muted">None yet</span>
            ) : (
              <div className="flex flex-wrap gap-2">
                {Object.entries(o.jobs).map(([state, n]) => (
                  <Pill
                    key={state}
                    tone={state === 'discarded' ? 'bad' : state === 'retryable' ? 'warn' : 'idle'}
                  >
                    {n} {state}
                  </Pill>
                ))}
              </div>
            )}
          </Stat>
          <Stat label="People">
            <div>
              {o.users.total} users, {o.users.admins} admin{o.users.admins === 1 ? '' : 's'}
            </div>
            <div>{o.users.activeSessions} active sessions</div>
            {o.users.pending > 0 && (
              <div className="mt-1">
                <Pill tone="warn">{o.users.pending} waiting to be added</Pill>
              </div>
            )}
          </Stat>
          <Stat label="Backups">
            {o.backup.configured ? (
              <Pill tone="ok">configured</Pill>
            ) : (
              <span className="text-ink-muted">
                Not configured. LedgerLens leaves backups to you.
              </span>
            )}
          </Stat>
        </div>
      )}
    </>
  )
}
