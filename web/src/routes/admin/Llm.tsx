import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../../api/client'
import type { components } from '../../api/schema'
import { Banner } from '../../components/Banner'
import { PageHeader } from '../../components/EmptyState'
import { Sheet } from '../../components/Sheet'
import { btn, card, ErrorLine, Loading, Pill, Table, td } from '../../components/ui'
import { must, mustOk } from '../../lib/api'
import { when } from '../../lib/format'
import { SettingsSection } from './Settings'

type Status = components['schemas']['AdminLlm']
type Usage = components['schemas']['LlmUsage']

const KEY = ['admin', 'llm'] as const
const CALLS = ['admin', 'llm', 'calls'] as const

function useLlmStatus() {
  return useQuery({
    queryKey: KEY,
    queryFn: async () => must(await api.GET('/admin/llm')),
    refetchInterval: 15_000,
  })
}

function useTest() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => must(await api.POST('/admin/llm/test')).results,
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

function useRun() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () => {
      mustOk(await api.POST('/admin/llm/run'))
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

function useCalls() {
  return useQuery({
    queryKey: CALLS,
    queryFn: async () => must(await api.GET('/admin/llm/calls')),
    refetchInterval: 15_000,
  })
}

/** Pretty-prints JSON text; anything else is shown as received. */
function pretty(text: string) {
  try {
    return JSON.stringify(JSON.parse(text), null, 2)
  } catch {
    return text
  }
}

function CallText({ title, text, cut }: { title: string; text: string; cut: boolean }) {
  return (
    <section className="mt-4">
      <h4 className="text-sm font-semibold text-ink-muted">{title}</h4>
      <pre className="mt-1 max-h-72 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-border bg-surface-2 p-3 font-mono text-xs">
        {text === '' ? '(empty)' : pretty(text)}
      </pre>
      {cut && (
        <p className="mt-1 text-xs text-ink-muted">
          Cut to the size limit (llm.capture_max_body_kb).
        </p>
      )}
    </section>
  )
}

function CallDetail({ id }: { id: number }) {
  const q = useQuery({
    queryKey: [...CALLS, id],
    queryFn: async () => must(await api.GET('/admin/llm/calls/{id}', { params: { path: { id } } })),
  })
  const c = q.data
  return (
    <div>
      <Loading query={q} />
      {c && (
        <>
          <p className="text-sm text-ink-muted">
            <span className="capitalize">{c.provider}</span> ·{' '}
            <span className="font-mono">{c.model}</span> ·{' '}
            {c.status === 0 ? 'no response' : `HTTP ${c.status}`} · {c.durationMs} ms
          </p>
          <p className="mt-1 break-all font-mono text-xs text-ink-muted">POST {c.url}</p>
          {c.failure && <p className="mt-1 break-all font-mono text-xs text-bad">{c.failure}</p>}
          <CallText title="Request body" text={c.request} cut={c.requestCut} />
          <CallText title="Response body" text={c.response} cut={c.responseCut} />
          <p className="mt-3 text-xs text-ink-muted">
            The API key is sent in a header and is never recorded.
          </p>
        </>
      )}
    </div>
  )
}

function Calls() {
  const q = useCalls()
  const [open, setOpen] = useState<number | null>(null)
  const calls = q.data?.calls ?? []
  return (
    <section>
      <h3 className="mb-2 text-sm font-semibold text-ink-muted">Recent requests</h3>
      <Loading query={q} />
      {q.data && !q.data.capturing && (
        <p className="mb-2 text-sm text-ink-muted">
          Recording is off (llm.capture_calls in Settings). Earlier requests are listed below.
        </p>
      )}
      {q.data &&
        (calls.length === 0 ? (
          <p className="text-sm text-ink-muted">
            None yet. Press Test or Run now; the exact request and response are kept here until the
            app restarts.
          </p>
        ) : (
          <Table head={['When', 'Provider', 'Kind', 'Result', 'Time', 'Tokens', '']}>
            {calls.map((c) => (
              <tr key={c.id}>
                <td className={`${td} whitespace-nowrap`}>{when(c.time)}</td>
                <td className={`${td} capitalize`}>{c.provider}</td>
                <td className={td}>{c.purpose}</td>
                <td className={td}>
                  {c.error ? <Pill tone="bad">{c.error}</Pill> : <Pill tone="ok">{c.status}</Pill>}
                </td>
                <td className={`${td} whitespace-nowrap`}>{c.durationMs} ms</td>
                <td className={td}>{number.format(c.inputTokens + c.outputTokens)}</td>
                <td className={td}>
                  <button type="button" className={btn} onClick={() => setOpen(c.id)}>
                    View
                  </button>
                </td>
              </tr>
            ))}
          </Table>
        ))}
      <Sheet open={open !== null} onClose={() => setOpen(null)} title="Request and response">
        {open !== null && <CallDetail id={open} />}
      </Sheet>
    </section>
  )
}

const number = new Intl.NumberFormat('en-CA')

function UsageCard({ title, u }: { title: string; u: Usage }) {
  return (
    <section className={card} aria-label={title}>
      <h3 className="text-sm font-semibold text-ink-muted">{title}</h3>
      <p className="mt-1 text-2xl font-semibold">
        {number.format(u.calls)}{' '}
        <span className="text-sm font-normal text-ink-muted">requests</span>
      </p>
      <p className="mt-1 text-sm text-ink-muted">
        {u.failed} failed · {number.format(u.merchants)} merchants answered ·{' '}
        {number.format(u.inputTokens + u.outputTokens)} tokens
      </p>
    </section>
  )
}

function Body({ s }: { s: Status }) {
  const test = useTest()
  const run = useRun()
  const configured = s.providers.filter((p) => p.configured)
  const ready = s.enabled && configured.length > 0
  // The newest request failed and none has worked since: suggestions are not arriving.
  const failing =
    ready && !!s.lastErrorAt && (!s.lastOkAt || Date.parse(s.lastErrorAt) > Date.parse(s.lastOkAt))
  return (
    <div className="space-y-4">
      {failing && (
        <Banner tone="bad" title="Suggestions are failing">
          The latest request to a language model failed
          {s.recentErrors[0] ? ` (${s.recentErrors[0].provider}: ${s.recentErrors[0].error})` : ''}
          {s.lastOkAt
            ? `, and none has worked since ${when(s.lastOkAt)}`
            : ' and none has worked yet'}
          . Rules still categorise what they know, and new merchants wait in Review. Press Test,
          then check the call log below.
        </Banner>
      )}
      <section className={card}>
        <div className="flex flex-wrap items-center gap-3">
          <Pill tone={ready ? 'ok' : 'idle'}>
            {!s.enabled ? 'turned off' : ready ? 'on' : 'no key yet'}
          </Pill>
          <p className="text-sm text-ink-muted">
            {ready
              ? 'New merchants are sent to the first provider that answers. Only the merchant name (digits hidden) and your category names are sent: never amounts, dates, accounts or people.'
              : s.enabled
                ? 'Nothing is sent anywhere until a key is added. New merchants wait in Review meanwhile. Add one under Provider, model and keys below (llm.gemini_api_key or llm.groq_api_key), then press Test.'
                : 'Turn llm.enabled on under Provider, model and keys below to use it.'}
          </p>
        </div>
        <ul className="mt-4 divide-y divide-border text-sm">
          {s.providers.map((p) => (
            <li key={p.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
              <span className="font-medium capitalize">{p.id}</span>
              <span className="font-mono text-xs text-ink-muted">{p.model || 'no model set'}</span>
              <Pill tone={p.configured ? 'ok' : 'idle'}>
                {p.configured ? 'configured' : 'not configured'}
              </Pill>
            </li>
          ))}
        </ul>
        <div className="mt-4 flex flex-wrap items-center gap-2">
          <button
            type="button"
            className={btn}
            disabled={test.isPending || configured.length === 0}
            onClick={() => test.mutate()}
          >
            Test
          </button>
          <button
            type="button"
            className={btn}
            disabled={run.isPending || !ready || s.pendingMerchants === 0}
            onClick={() => run.mutate()}
          >
            Run now
          </button>
          <span className="text-sm text-ink-muted">
            {number.format(s.pendingMerchants)} merchant{s.pendingMerchants === 1 ? '' : 's'}{' '}
            waiting
          </span>
          {run.isSuccess && <span className="text-sm text-brand">Queued.</span>}
        </div>
        <ErrorLine error={test.error ?? run.error} />
        {test.data && (
          <ul className="mt-3 space-y-1 text-sm" aria-label="Test results">
            {test.data.map((r) => (
              <li key={r.provider}>
                <span className="capitalize">{r.provider}</span>:{' '}
                {r.ok ? (
                  <Pill tone="ok">worked in {r.durationMs ?? 0} ms</Pill>
                ) : (
                  <Pill tone="bad">{r.error ?? 'failed'}</Pill>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
      <SettingsSection tab="llm" title="Provider, model and keys" />
      <div className="grid gap-4 sm:grid-cols-2">
        <UsageCard title="Today (UTC)" u={s.today} />
        <UsageCard title="This month" u={s.month} />
      </div>
      <Calls />
      <section>
        <h3 className="mb-2 text-sm font-semibold text-ink-muted">Recent errors</h3>
        {s.recentErrors.length === 0 ? (
          <p className="text-sm text-ink-muted">None.</p>
        ) : (
          <Table head={['When', 'Provider', 'Error']}>
            {s.recentErrors.map((e) => (
              <tr key={`${e.time}-${e.provider}`}>
                <td className={`${td} whitespace-nowrap`}>{when(e.time)}</td>
                <td className={`${td} capitalize`}>{e.provider}</td>
                <td className={`${td} font-mono text-xs`}>{e.error}</td>
              </tr>
            ))}
          </Table>
        )}
      </section>
    </div>
  )
}

export function Llm() {
  const q = useLlmStatus()
  return (
    <>
      <PageHeader title="LLM" />
      <Loading query={q} />
      {q.data && <Body s={q.data} />}
    </>
  )
}
