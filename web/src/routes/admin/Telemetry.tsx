import { useState } from 'react'
import { PageHeader } from '../../components/EmptyState'
import { Segmented } from '../../components/Segmented'
import { card, Loading, Pill, Table, td } from '../../components/ui'
import { useSize } from '../../components/useSize'
import { type Telemetry as Data, useTelemetry } from './api'

type Day = Data['days'][number]
type Coverage = Data['coverage']

const number = new Intl.NumberFormat('en-CA')
const RANGES = [
  { value: '7', label: '7 days' },
  { value: '14', label: '14 days' },
  { value: '30', label: '30 days' },
  { value: '90', label: '90 days' },
]

// Days arrive as YYYY-MM-DD in the server's zone; format without a zone shift.
function shortDay(d: string) {
  const [, m = 1, dd = 1] = d.split('-').map(Number)
  return new Date(2000, m - 1, dd).toLocaleDateString('en-CA', { month: 'short', day: 'numeric' })
}

function sum(days: Day[], f: (d: Day) => number) {
  return days.reduce((n, d) => n + f(d), 0)
}

const H = 160
const PAD = { l: 4, r: 4, t: 8, b: 20 }

/** Requests per day as bars; the part that failed with a 5xx is drawn on top in red. */
function RequestsChart({ days }: { days: Day[] }) {
  // Drawn at its own width so labels stay readable on a phone.
  const [ref, size] = useSize()
  const W = Math.round(size.width) || 600
  const max = Math.max(1, ...days.map((d) => d.requests))
  const slot = (W - PAD.l - PAD.r) / days.length
  const bw = Math.max(2, slot * 0.7)
  const h = (n: number) => ((H - PAD.t - PAD.b) * n) / max
  const every = Math.ceil(days.length / Math.max(2, Math.floor(W / 70)))
  return (
    <div ref={ref}>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={`Requests per day, ${number.format(sum(days, (d) => d.requests))} in total`}
        className="w-full"
      >
        <line
          x1={PAD.l}
          x2={W - PAD.r}
          y1={H - PAD.b}
          y2={H - PAD.b}
          className="stroke-border-strong"
        />
        {days.map((d, i) => {
          const x = PAD.l + i * slot + (slot - bw) / 2
          const ok = d.requests - d.serverErrors
          return (
            <g key={d.day}>
              <title>{`${shortDay(d.day)}: ${d.requests} requests, ${d.serverErrors} failed`}</title>
              <rect
                x={x}
                y={H - PAD.b - h(ok)}
                width={bw}
                height={h(ok)}
                rx={1.5}
                className="fill-brand"
              />
              {d.serverErrors > 0 && (
                <rect
                  x={x}
                  y={H - PAD.b - h(d.requests)}
                  width={bw}
                  height={Math.max(3, h(d.serverErrors))}
                  className="fill-danger"
                />
              )}
              {i % every === 0 && (
                <text
                  x={x + bw / 2}
                  y={H - 5}
                  textAnchor="middle"
                  className="fill-ink-muted text-[10px]"
                >
                  {shortDay(d.day)}
                </text>
              )}
            </g>
          )
        })}
      </svg>
    </div>
  )
}

function Stat({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <section className={card} aria-label={label}>
      <h3 className="text-sm font-semibold text-ink-muted">{label}</h3>
      <p className="mt-1 text-2xl font-semibold">{value}</p>
      {note && <p className="mt-1 text-sm text-ink-muted">{note}</p>}
    </section>
  )
}

const SOURCES: { key: keyof Omit<Coverage, 'transactions'>; label: string; cls: string }[] = [
  { key: 'byRule', label: 'By a rule', cls: 'fill-brand' },
  { key: 'byStatement', label: 'From the statement', cls: 'fill-brand-strong' },
  { key: 'byLlm', label: 'By the language model', cls: 'fill-warn' },
  { key: 'byUser', label: 'By you', cls: 'fill-positive' },
  { key: 'uncategorised', label: 'Not categorised', cls: 'fill-border-strong' },
]

function pct(n: number, of: number) {
  return of === 0 ? '0%' : `${Math.round((n / of) * 100)}%`
}

function CoverageBar({ c }: { c: Coverage }) {
  let x = 0
  return (
    <>
      <svg
        viewBox="0 0 100 6"
        preserveAspectRatio="none"
        role="img"
        aria-label={`${pct(c.transactions - c.uncategorised, c.transactions)} of transactions have a category`}
        className="h-4 w-full overflow-hidden rounded-sm"
      >
        <rect width="100" height="6" className="fill-surface-2" />
        {c.transactions > 0 &&
          SOURCES.map((s) => {
            const w = (c[s.key] / c.transactions) * 100
            const r = <rect key={s.key} x={x} width={w} height="6" className={s.cls} />
            x += w
            return r
          })}
      </svg>
      <ul className="mt-3 grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2">
        {SOURCES.map((s) => (
          <li key={s.key} className="flex items-center justify-between gap-3">
            <span className="flex items-center gap-2">
              <svg viewBox="0 0 10 10" className="size-3" aria-hidden="true">
                <rect width="10" height="10" rx="2" className={s.cls} />
              </svg>
              {s.label}
            </span>
            <span className="tabular-nums text-ink-muted">
              {number.format(c[s.key])} · {pct(c[s.key], c.transactions)}
            </span>
          </li>
        ))}
      </ul>
    </>
  )
}

function Body({ t }: { t: Data }) {
  const requests = sum(t.days, (d) => d.requests)
  const errors = sum(t.days, (d) => d.serverErrors)
  const llm = sum(t.days, (d) => d.llmCalls)
  const worstP95 = Math.max(0, ...t.days.map((d) => d.p95Ms))
  const [showTable, setShowTable] = useState(false)
  return (
    <div className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-3">
        <Stat label="Requests" value={number.format(requests)} note={`${t.days.length} days`} />
        <Stat
          label="Server errors"
          value={number.format(errors)}
          note={requests ? `${((errors / requests) * 100).toFixed(1)}% of requests` : undefined}
        />
        <Stat
          label="Language model calls"
          value={number.format(llm)}
          note={`slowest day p95 ${worstP95} ms`}
        />
      </div>

      <section className={card} aria-labelledby="req-h">
        <div className="flex items-center justify-between gap-3">
          <h3 id="req-h" className="text-sm font-semibold text-ink-muted">
            Requests per day
          </h3>
          <span className="flex items-center gap-3 text-xs text-ink-muted">
            <span className="flex items-center gap-1">
              <svg viewBox="0 0 10 10" className="size-3" aria-hidden="true">
                <rect width="10" height="10" rx="2" className="fill-brand" />
              </svg>
              OK
            </span>
            <span className="flex items-center gap-1">
              <svg viewBox="0 0 10 10" className="size-3" aria-hidden="true">
                <rect width="10" height="10" rx="2" className="fill-danger" />
              </svg>
              Server error
            </span>
          </span>
        </div>
        <RequestsChart days={t.days} />
        <button
          type="button"
          aria-expanded={showTable}
          className="mt-2 text-sm text-brand underline"
          onClick={() => setShowTable((v) => !v)}
        >
          {showTable ? 'Hide the table' : 'Show as a table'}
        </button>
        {showTable && (
          <div className="mt-2">
            <Table head={['Day', 'Requests', 'Errors', 'p50 ms', 'p95 ms', 'LLM calls']}>
              {[...t.days].reverse().map((d) => (
                <tr key={d.day} className="tabular-nums">
                  <td className={td}>{d.day}</td>
                  <td className={td}>{number.format(d.requests)}</td>
                  <td className={td}>{d.serverErrors}</td>
                  <td className={td}>{d.p50Ms}</td>
                  <td className={td}>{d.p95Ms}</td>
                  <td className={td}>{d.llmCalls}</td>
                </tr>
              ))}
            </Table>
          </div>
        )}
      </section>

      <section className={card} aria-labelledby="cov-h">
        <h3 id="cov-h" className="mb-3 text-sm font-semibold text-ink-muted">
          How transactions got their category
        </h3>
        {t.coverage.transactions === 0 ? (
          <p className="text-sm text-ink-muted">No transactions yet.</p>
        ) : (
          <CoverageBar c={t.coverage} />
        )}
        <p className="mt-3 text-xs text-ink-muted">
          Your household only; transfers and card payments are left out.
        </p>
      </section>

      <section aria-labelledby="parsers-h">
        <h3 id="parsers-h" className="mb-2 text-sm font-semibold text-ink-muted">
          Imports by parser
        </h3>
        {t.parsers.length === 0 ? (
          <p className="text-sm text-ink-muted">No imports yet.</p>
        ) : (
          <Table head={['Parser', 'Imports', 'Committed', 'Held', 'Failed', 'Scanned (OCR)']}>
            {t.parsers.map((p) => (
              <tr key={p.parserId} className="tabular-nums">
                <td className={`${td} font-mono text-xs`}>{p.parserId}</td>
                <td className={td}>{p.imports}</td>
                <td className={td}>{p.committed}</td>
                <td className={td}>{p.held > 0 ? <Pill tone="warn">{p.held}</Pill> : 0}</td>
                <td className={td}>{p.failed > 0 ? <Pill tone="bad">{p.failed}</Pill> : 0}</td>
                <td className={td}>{p.ocr}</td>
              </tr>
            ))}
          </Table>
        )}
      </section>
      <p className="text-xs text-ink-muted">
        All figures come from this server's own records. Nothing is sent anywhere.
      </p>
    </div>
  )
}

export function Telemetry() {
  const [range, setRange] = useState('14')
  const q = useTelemetry(Number(range))
  return (
    <>
      <PageHeader title="Telemetry" />
      <Segmented
        label="Period"
        options={RANGES}
        value={range}
        onChange={setRange}
        className="mb-4"
      />
      <Loading query={q} />
      {q.data && <Body t={q.data} />}
    </>
  )
}
