import { useState } from 'react'
import { PageHeader } from '../../components/EmptyState'
import { btn, ErrorLine, input, Loading, Pill, Table, td } from '../../components/ui'
import { when } from '../../lib/format'
import { type Job, type JobState, useJobAction, useJobs } from './api'

const STATES: JobState[] = [
  'running',
  'available',
  'scheduled',
  'retryable',
  'completed',
  'discarded',
  'cancelled',
  'pending',
]
const TONE: Record<JobState, 'ok' | 'warn' | 'bad' | 'idle'> = {
  running: 'ok',
  available: 'idle',
  scheduled: 'idle',
  pending: 'idle',
  completed: 'ok',
  retryable: 'warn',
  discarded: 'bad',
  cancelled: 'idle',
}
const FINISHED: JobState[] = ['completed', 'discarded', 'cancelled']

function Row({ job }: { job: Job }) {
  const retry = useJobAction('retry')
  const cancel = useJobAction('cancel')
  const done = FINISHED.includes(job.state)
  return (
    <tr>
      <td className={`${td} font-mono text-xs`}>{job.id}</td>
      <td className={td}>
        {job.kind}
        {job.lastError && <div className="mt-1 text-xs text-danger">{job.lastError}</div>}
        <ErrorLine error={retry.error ?? cancel.error} />
      </td>
      <td className={td}>
        <Pill tone={TONE[job.state]}>{job.state}</Pill>
      </td>
      <td className={td}>
        {job.attempt}/{job.maxAttempts}
      </td>
      <td className={`${td} whitespace-nowrap`}>{when(job.finalizedAt ?? job.scheduledAt)}</td>
      <td className={`${td} whitespace-nowrap`}>
        <button
          type="button"
          className={btn}
          disabled={retry.isPending || job.state === 'running'}
          onClick={() => retry.mutate(job.id)}
        >
          Run again
        </button>{' '}
        {!done && (
          <button
            type="button"
            className={btn}
            disabled={cancel.isPending}
            onClick={() => cancel.mutate(job.id)}
          >
            Cancel
          </button>
        )}
      </td>
    </tr>
  )
}

export function Jobs() {
  const [state, setState] = useState<JobState | ''>('')
  const q = useJobs({ state: state || undefined, limit: 100 })
  return (
    <>
      <PageHeader title="Jobs">
        Background work, newest first. Refreshes every few seconds.
      </PageHeader>
      <select
        aria-label="State"
        value={state}
        onChange={(e) => setState(e.target.value as JobState | '')}
        className={`${input} mb-4`}
      >
        <option value="">All states</option>
        {STATES.map((s) => (
          <option key={s} value={s}>
            {s}
          </option>
        ))}
      </select>
      <Loading query={q} />
      {q.data &&
        (q.data.length === 0 ? (
          <p className="text-sm text-ink-muted">No jobs.</p>
        ) : (
          <Table head={['Id', 'Job', 'State', 'Attempt', 'When', '']}>
            {q.data.map((j) => (
              <Row key={j.id} job={j} />
            ))}
          </Table>
        ))}
    </>
  )
}
