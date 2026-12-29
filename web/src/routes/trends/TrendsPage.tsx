import { type ReactNode, useId, useState } from 'react'
import { useCategoryIndex } from '../../api/hooks/categories'
import { useTrends } from '../../api/hooks/insights'
import { CategoryIcon } from '../../components/CategoryIcon'
import { ChartTip } from '../../components/ChartTip'
import { Chip } from '../../components/Chip'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { Segmented } from '../../components/Segmented'
import { card, Loading } from '../../components/ui'
import { useSize } from '../../components/useSize'
import { WhoFilter } from '../../components/WhoFilter'
import { monthLabel } from '../../lib/dates'
import { formatDollars } from '../../lib/money'
import { useMonthAndWho } from '../../lib/useMonthAndWho'
import { ChartSvg } from './ChartSvg'
import {
  axisLabel,
  axisLabels,
  categorySeries,
  keptShare,
  niceTicks,
  rangeLabel,
  runs,
  steadyGap,
  type TrendMonth,
} from './model'

const money = (c: number) => formatDollars(c, { sign: 'signed' })

export function TrendsPage() {
  const { who, setWho } = useMonthAndWho()
  const [range, setRange] = useState<6 | 12>(12)
  const q = useTrends(range, who)
  const data = q.data

  return (
    <>
      <PageHeader title="Trends" />
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Segmented
          label="Range"
          value={String(range) as '6' | '12'}
          onChange={(v) => setRange(v === '6' ? 6 : 12)}
          options={[
            { value: '6', label: '6 months' },
            { value: '12', label: '12 months' },
          ]}
        />
        <WhoFilter value={who} onChange={setWho} />
      </div>
      {!data ? (
        <Loading query={q} />
      ) : data.months.length < 2 ? (
        <EmptyState icon="trend" title="No trends yet">
          Trends need at least two months of statements.
        </EmptyState>
      ) : (
        <div className="grid grid-cols-1 gap-4">
          <Headline months={data.months} />
          <InOutKeptCard months={data.months} />
          <CategoriesCard trends={data} />
          <details className="group">
            <summary className="flex h-10 cursor-pointer items-center gap-2 rounded-md px-2 text-sm font-medium text-brand hover:bg-surface-2">
              <Icon name="chevR" className="size-4 transition-transform group-open:rotate-90" />
              Is spending keeping up with income?
            </summary>
            <div className="mt-2">
              <SteadyCard months={data.months} />
            </div>
          </details>
        </div>
      )}
    </>
  )
}

/** One sentence: the answer most people come here for. */
function Headline({ months }: { months: TrendMonth[] }) {
  const done = months.filter((m) => m.complete)
  const pct = keptShare(done)
  if (pct === undefined) return null
  return (
    <p className="m-0 font-serif text-2xl font-semibold">
      You usually keep about {pct}% of what comes in
      <span className="block font-sans text-sm font-normal text-ink-muted">
        {rangeLabel(done.map((m) => m.month))}. One-offs (hatched) are kept apart so a single big
        purchase does not change the story.
      </span>
    </p>
  )
}

/* ---------- shared bits ---------- */

function Card({
  title,
  icon,
  aside,
  legend,
  chart,
  table,
}: {
  title: string
  icon: 'trend' | 'target'
  aside?: ReactNode
  legend?: ReactNode
  chart: ReactNode
  table: ReactNode
}) {
  const [view, setView] = useState<'chart' | 'table'>('chart')
  return (
    <section className={card} aria-label={title}>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <h2 className="flex items-center gap-2 font-serif text-lg font-semibold">
          <Icon name={icon} className="size-5 text-brand" />
          {title}
        </h2>
        {aside}
        <span className="flex-1" />
        <button
          type="button"
          className="h-8 rounded-md px-2 text-[13px] font-medium text-brand hover:bg-surface-2"
          title={`${title}: show as ${view === 'chart' ? 'table' : 'chart'}`}
          onClick={() => setView(view === 'chart' ? 'table' : 'chart')}
        >
          {view === 'chart' ? 'Table' : 'Chart'}
        </button>
      </div>
      {view === 'chart' ? (
        <>
          {legend && (
            <div className="mb-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-ink-muted">
              {legend}
            </div>
          )}
          {chart}
        </>
      ) : (
        table
      )}
    </section>
  )
}

function LegendKey({
  children,
  style,
  className = '',
}: {
  children: ReactNode
  style?: React.CSSProperties
  className?: string
}) {
  return (
    <span className="inline-flex items-center gap-1.5">
      <i
        aria-hidden="true"
        className={`inline-block size-3 rounded-sm ${className}`}
        style={style}
      />
      {children}
    </span>
  )
}

function DataTable({ head, rows }: { head: string[]; rows: ReactNode[][] }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-sm">
        <thead className="border-b border-border text-xs uppercase tracking-wide text-ink-muted">
          <tr>
            {head.map((h, i) => (
              <th
                key={h}
                scope="col"
                className={`px-3 py-2 font-semibold ${i ? 'text-right' : ''}`}
              >
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {rows.map((r, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: static rows
            <tr key={i}>
              {r.map((c, j) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: static cells
                <td key={j} className={`px-3 py-2 tabular-nums ${j ? 'text-right' : ''}`}>
                  {c}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const label = (m: TrendMonth) => `${monthLabel(m.month, 'short')}${m.complete ? '' : ' (partial)'}`

/** Width of a chart: its box, or a sensible size before it has been measured. */
function useChartWidth() {
  const [ref, size] = useSize<HTMLDivElement>()
  return [ref, size.width > 0 ? size.width : 640] as const
}

const PL = 44

/* ---------- in, out and kept ---------- */

function InOutKeptCard({ months }: { months: TrendMonth[] }) {
  const id = useId().replace(/:/g, '')
  const [ref, W] = useChartWidth()
  const [active, setActive] = useState<number | null>(null)
  const H = 260
  const PT = 8
  const PB = 24
  const all = months.flatMap((m) => [m.inCents, m.outCents, m.keptCents, 0])
  const { ticks, min, max } = niceTicks(Math.min(...all), Math.max(...all))
  const y = (v: number) => PT + (H - PT - PB) * (1 - (v - min) / (max - min))
  const bw = (W - PL) / months.length
  const w = Math.max(3, Math.min(18, bw / 4 - 2))
  const bar = (x: number, from: number, to: number) => ({
    x,
    y: Math.min(y(from), y(to)),
    width: w,
    height: Math.max(0, Math.abs(y(from) - y(to))),
  })
  const labelAt = new Map(
    axisLabels(
      months.map((m) => m.month),
      bw,
    ).map((l) => [l.index, l.text]),
  )

  const at = active !== null ? months[active] : undefined
  return (
    <Card
      title="In, out and kept, every month"
      icon="trend"
      legend={
        <>
          <LegendKey style={{ background: 'var(--positive)', opacity: 0.55 }}>In</LegendKey>
          <LegendKey style={{ background: 'var(--flow-root)' }}>Out</LegendKey>
          <LegendKey style={{ background: 'var(--brand)' }}>Kept</LegendKey>
          <LegendKey
            style={{
              background: `repeating-linear-gradient(45deg, var(--ink) 0 2px, transparent 2px 5px)`,
            }}
          >
            One-off (inside the bar)
          </LegendKey>
          <LegendKey className="border border-dashed border-ink-muted">Partial month</LegendKey>
        </>
      }
      chart={
        <div ref={ref} className="relative">
          <ChartSvg
            width={W}
            height={H}
            label={`In, out and kept per month. Latest: ${monthLabel(months[months.length - 1]?.month ?? '')}, in ${money(months[months.length - 1]?.inCents ?? 0)}, out ${money(months[months.length - 1]?.outCents ?? 0)}, kept ${money(months[months.length - 1]?.keptCents ?? 0)}. The table view has every month.`}
            pick={(x) => (x < PL ? null : Math.min(months.length - 1, Math.floor((x - PL) / bw)))}
            onActive={setActive}
          >
            <defs>
              <pattern
                id={`${id}-in`}
                width="6"
                height="6"
                patternUnits="userSpaceOnUse"
                patternTransform="rotate(45)"
              >
                <rect width="6" height="6" fill="var(--surface)" />
                <rect width="3" height="6" fill="var(--positive)" />
              </pattern>
              <pattern
                id={`${id}-out`}
                width="6"
                height="6"
                patternUnits="userSpaceOnUse"
                patternTransform="rotate(45)"
              >
                <rect width="6" height="6" fill="var(--surface)" />
                <rect width="3" height="6" fill="var(--flow-root)" />
              </pattern>
            </defs>
            {ticks.map((t) => (
              <g key={t}>
                <line
                  x1={PL}
                  x2={W}
                  y1={y(t)}
                  y2={y(t)}
                  stroke="var(--gridline, var(--border))"
                  strokeWidth={t === 0 ? 1.5 : 1}
                />
                <text
                  x={PL - 6}
                  y={y(t) + 4}
                  textAnchor="end"
                  className="fill-ink-muted text-[11px]"
                >
                  {axisLabel(t)}
                </text>
              </g>
            ))}
            {months.map((m, j) => {
              const x = PL + j * bw
              const cx = x + bw / 2
              const inSteady = m.inCents - m.oneOffInCents
              const outSteady = m.outCents - m.oneOffOutCents
              const xi = cx - 1.5 * w - 2
              const xo = cx - w / 2
              const xk = cx + w / 2 + 2
              return (
                <g key={m.month}>
                  {!m.complete && (
                    <rect
                      x={x + 1}
                      y={PT}
                      width={bw - 2}
                      height={H - PT - PB}
                      rx={4}
                      fill="none"
                      stroke="var(--border-strong)"
                      strokeDasharray="4 3"
                    />
                  )}
                  <g opacity={m.complete ? 1 : 0.7}>
                    <rect {...bar(xi, 0, inSteady)} rx={3} fill="var(--positive)" opacity={0.55} />
                    {m.oneOffInCents > 0 && (
                      <rect
                        {...bar(xi, inSteady, m.inCents)}
                        rx={3}
                        fill={`url(#${id}-in)`}
                        stroke="var(--positive)"
                        strokeWidth={1}
                      />
                    )}
                    <rect {...bar(xo, 0, outSteady)} rx={3} fill="var(--flow-root)" />
                    {m.oneOffOutCents > 0 && (
                      <rect
                        {...bar(xo, outSteady, m.outCents)}
                        rx={3}
                        fill={`url(#${id}-out)`}
                        stroke="var(--flow-root)"
                        strokeWidth={1}
                      />
                    )}
                    <rect {...bar(xk, 0, m.keptCents)} rx={3} fill="var(--brand)" />
                  </g>
                  {labelAt.has(j) && (
                    <text
                      x={cx}
                      y={H - 7}
                      textAnchor="middle"
                      className="fill-ink-muted text-[11px]"
                    >
                      {labelAt.get(j)}
                      {m.complete ? '' : '*'}
                    </text>
                  )}
                </g>
              )
            })}
          </ChartSvg>
          <ChartTip at={active !== null ? { x: PL + (active + 0.5) * bw, y: 40 } : null} width={W}>
            {at && (
              <div className="grid gap-0.5">
                <b>
                  {monthLabel(at.month)}
                  {at.complete ? '' : ' · partial'}
                </b>
                <span className="tabular-nums">
                  In {money(at.inCents)}
                  {at.oneOffInCents ? ` (one-off ${money(at.oneOffInCents)})` : ''}
                </span>
                <span className="tabular-nums">
                  Out {money(at.outCents)}
                  {at.oneOffOutCents ? ` (one-off ${money(at.oneOffOutCents)})` : ''}
                </span>
                <span className="tabular-nums">Kept {money(at.keptCents)}</span>
              </div>
            )}
          </ChartTip>
        </div>
      }
      table={
        <DataTable
          head={['Month', 'In', 'In: one-off part', 'Out', 'Out: one-off part', 'Kept']}
          rows={months.map((m) => [
            label(m),
            money(m.inCents),
            money(m.oneOffInCents),
            money(m.outCents),
            money(m.oneOffOutCents),
            money(m.keptCents),
          ])}
        />
      }
    />
  )
}

/* ---------- steady in vs steady out ---------- */

function SteadyCard({ months }: { months: TrendMonth[] }) {
  const [ref, W] = useChartWidth()
  const [active, setActive] = useState<number | null>(null)
  const H = 220
  const PT = 8
  const PB = 24
  const n = months.length
  const known = (i: number) =>
    months[i]?.steadyInCents !== undefined && months[i]?.steadyOutCents !== undefined
  const vals = months
    .flatMap((m) => [m.steadyInCents, m.steadyOutCents])
    .filter((v): v is number => v !== undefined)
  const gap = steadyGap(months)
  const { ticks, min, max } = vals.length
    ? niceTicks(Math.min(...vals), Math.max(...vals))
    : { ticks: [], min: 0, max: 1 }
  const y = (v: number) => PT + (H - PT - PB) * (1 - (v - min) / (max - min))
  const step = n > 1 ? (W - PL - 26) / (n - 1) : 0
  const px = (i: number) => PL + 6 + i * step
  const segs = runs(n, known)
  const line = (key: 'steadyInCents' | 'steadyOutCents', seg: number[]) =>
    seg.map((i) => `${px(i)},${y(months[i]?.[key] as number)}`).join(' ')
  const labelAt = new Map(
    axisLabels(
      months.map((m) => m.month),
      step,
    ).map((l) => [l.index, l.text]),
  )
  const at = active !== null ? months[active] : undefined

  return (
    <Card
      title="Steady income vs steady spending"
      icon="trend"
      aside={
        gap && (
          <Chip tone={gap.change >= 0 ? 'good' : 'warn'} icon={gap.change >= 0 ? 'up' : 'down'}>
            Room to save {gap.change >= 0 ? '+' : '\u2212'}
            {formatDollars(Math.abs(gap.change), { sign: 'abs' })} since{' '}
            {monthLabel(gap.since, 'short')}
          </Chip>
        )
      }
      legend={
        <>
          <LegendKey style={{ background: 'var(--positive)' }}>Steady in</LegendKey>
          <LegendKey style={{ background: 'var(--flow-root)' }}>Steady out</LegendKey>
          <LegendKey style={{ background: 'var(--brand-soft)' }}>Room to save</LegendKey>
        </>
      }
      chart={
        vals.length === 0 ? (
          <p className="text-sm text-ink-muted">
            The steady lines need at least two complete months of history.
          </p>
        ) : (
          <div ref={ref} className="relative">
            <ChartSvg
              width={W}
              height={H}
              label="Steady income and steady spending per month. The table view has every month."
              pick={(x) =>
                n > 1 && step > 0
                  ? Math.max(0, Math.min(n - 1, Math.round((x - PL - 6) / step)))
                  : null
              }
              onActive={setActive}
            >
              {ticks.map((t) => (
                <g key={t}>
                  <line
                    x1={PL}
                    x2={W}
                    y1={y(t)}
                    y2={y(t)}
                    stroke="var(--gridline, var(--border))"
                  />
                  <text
                    x={PL - 6}
                    y={y(t) + 4}
                    textAnchor="end"
                    className="fill-ink-muted text-[11px]"
                  >
                    {axisLabel(t)}
                  </text>
                </g>
              ))}
              {segs.map((seg) => (
                <g key={seg[0]}>
                  {seg.length > 1 && (
                    <polygon
                      fill="var(--brand-soft)"
                      points={`${line('steadyInCents', seg)} ${line('steadyOutCents', seg).split(' ').reverse().join(' ')}`}
                    />
                  )}
                  <polyline
                    points={line('steadyInCents', seg)}
                    fill="none"
                    stroke="var(--positive)"
                    strokeWidth={2.5}
                    strokeLinejoin="round"
                  />
                  <polyline
                    points={line('steadyOutCents', seg)}
                    fill="none"
                    stroke="var(--flow-root)"
                    strokeWidth={2.5}
                    strokeLinejoin="round"
                    strokeDasharray="1 0"
                  />
                  {seg.length === 1 && (
                    <>
                      <circle
                        cx={px(seg[0] as number)}
                        cy={y(months[seg[0] as number]?.steadyInCents as number)}
                        r={3.5}
                        fill="var(--positive)"
                      />
                      <circle
                        cx={px(seg[0] as number)}
                        cy={y(months[seg[0] as number]?.steadyOutCents as number)}
                        r={3.5}
                        fill="var(--flow-root)"
                      />
                    </>
                  )}
                </g>
              ))}
              {months.map((m, i) => (
                <g key={m.month}>
                  {labelAt.has(i) && (
                    <text
                      x={px(i)}
                      y={H - 7}
                      textAnchor="middle"
                      className="fill-ink-muted text-[11px]"
                    >
                      {labelAt.get(i)}
                    </text>
                  )}
                </g>
              ))}
            </ChartSvg>
            <ChartTip
              at={active !== null && at && known(active) ? { x: px(active), y: 40 } : null}
              width={W}
            >
              {at && known(active as number) && (
                <div className="grid gap-0.5 tabular-nums">
                  <b>{monthLabel(at.month)}</b>
                  <span>Steady in {money(at.steadyInCents as number)}</span>
                  <span>Steady out {money(at.steadyOutCents as number)}</span>
                  <span>
                    Room {money((at.steadyInCents as number) - (at.steadyOutCents as number))}
                  </span>
                </div>
              )}
            </ChartTip>
          </div>
        )
      }
      table={
        <DataTable
          head={['Month', 'Steady in', 'Steady out', 'Room to save']}
          rows={months.map((m) => [
            label(m),
            m.steadyInCents === undefined ? '–' : money(m.steadyInCents),
            m.steadyOutCents === undefined ? '–' : money(m.steadyOutCents),
            known(months.indexOf(m))
              ? money((m.steadyInCents as number) - (m.steadyOutCents as number))
              : '–',
          ])}
        />
      }
    />
  )
}

/* ---------- categories ---------- */

function CategoriesCard({
  trends,
}: {
  trends: { months: TrendMonth[]; categories: Parameters<typeof categorySeries>[0]['categories'] }
}) {
  const { index } = useCategoryIndex()
  const series = categorySeries(trends as Parameters<typeof categorySeries>[0])
  const months = trends.months
  const name = (id?: string) => (id ? (index.byId.get(id)?.name ?? 'Category') : 'Uncategorised')
  return (
    <Card
      title="Each category vs its usual"
      icon="target"
      legend={
        <span>Dashed line: the category's usual month. Darker bars are 10% or more over it.</span>
      }
      chart={
        series.length === 0 ? (
          <p className="text-sm text-ink-muted">No spending in these months.</p>
        ) : (
          <ul className="m-0 grid list-none grid-cols-1 gap-5 p-0 sm:grid-cols-2 xl:grid-cols-4">
            {series.map((c) => {
              const cat = c.categoryId ? index.byId.get(c.categoryId) : undefined
              return (
                <li key={c.categoryId ?? 'none'}>
                  <div className="mb-1 flex items-center gap-2">
                    <CategoryIcon
                      icon={cat?.icon}
                      color={index.color(c.categoryId)}
                      className="size-7"
                    />
                    <b className="truncate text-sm">{name(c.categoryId)}</b>
                    <span className="ml-auto text-xs text-ink-muted tabular-nums">
                      {money(c.cents[c.cents.length - 1] ?? 0)}
                    </span>
                  </div>
                  <MiniBars
                    months={months}
                    cents={c.cents}
                    usual={c.usualCents}
                    color={index.color(c.categoryId)}
                    name={name(c.categoryId)}
                  />
                </li>
              )
            })}
          </ul>
        )
      }
      table={
        <DataTable
          head={['Category', ...months.map(label), 'Usual']}
          rows={series.map((c) => [
            name(c.categoryId),
            ...c.cents.map(money),
            c.usualCents === undefined ? '–' : money(c.usualCents),
          ])}
        />
      }
    />
  )
}

function MiniBars({
  months,
  cents,
  usual,
  color,
  name,
}: {
  months: TrendMonth[]
  cents: number[]
  usual?: number
  color: string
  name: string
}) {
  const [ref, W] = useChartWidth()
  const [active, setActive] = useState<number | null>(null)
  const H = 64
  const top = Math.max(1, ...cents, usual ?? 0) * 1.05
  const bw = W / cents.length
  const h = (v: number) => (Math.max(0, v) / top) * H
  return (
    <div ref={ref} className="relative">
      <ChartSvg
        width={W}
        height={H}
        label={`${name} by month. The table view has every month.`}
        pick={(x) => Math.max(0, Math.min(cents.length - 1, Math.floor(x / bw)))}
        onActive={setActive}
      >
        {cents.map((v, j) => (
          <g key={months[j]?.month ?? j}>
            <rect
              x={j * bw + 1}
              y={H - h(v)}
              width={Math.max(2, bw - 3)}
              height={h(v)}
              rx={2}
              fill={color}
              opacity={usual !== undefined && v > usual * 1.1 ? 1 : 0.5}
              strokeDasharray={months[j]?.complete === false ? '3 2' : undefined}
              stroke={months[j]?.complete === false ? color : undefined}
            />
          </g>
        ))}
        {usual !== undefined && (
          <line
            x1={0}
            x2={W}
            y1={H - h(usual)}
            y2={H - h(usual)}
            stroke="var(--ink)"
            strokeDasharray="3 2"
          />
        )}
      </ChartSvg>
      <ChartTip at={active !== null ? { x: (active + 0.5) * bw, y: 20 } : null} width={W}>
        {active !== null && (
          <div className="grid gap-0.5 tabular-nums">
            <b>
              {name} · {monthLabel(months[active]?.month ?? '2000-01', 'short')}
            </b>
            <span>Spent {money(cents[active] ?? 0)}</span>
            {usual !== undefined && <span>Usual {money(usual)}</span>}
          </div>
        )}
      </ChartTip>
    </div>
  )
}
