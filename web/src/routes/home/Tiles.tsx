import type { HomeSummary } from '../../api/hooks/insights'
import { Chip } from '../../components/Chip'
import { Icon, type IconName } from '../../components/Icon'
import { card } from '../../components/ui'
import { formatDollars } from '../../lib/money'
import { GapSpark } from './GapSpark'
import { historyPoints, realCount } from './series'

const $ = (c: number) => formatDollars(c, { sign: 'abs' })

type Props = { home: HomeSummary; knownMonths: string[] }

/** Money in, out and kept: the figure, seven months of shape, and how it compares with usual. */
export function Tiles({ home, knownMonths }: Props) {
  const { complete, month } = home
  const incomeCents = home.in.cents
  const tiles: {
    key: string
    icon: IconName
    label: string
    stat: HomeSummary['in']
    color: string
    /** Is a higher figure than usual good news? */
    upIsGood: boolean
  }[] = [
    {
      key: 'in',
      icon: 'wallet',
      label: 'Money in',
      stat: home.in,
      color: 'var(--positive)',
      upIsGood: true,
    },
    {
      key: 'out',
      icon: 'receipt',
      label: 'Money out',
      stat: home.out,
      color: 'var(--flow-root)',
      upIsGood: false,
    },
    {
      key: 'kept',
      icon: 'dollar',
      label: 'Kept',
      stat: home.kept,
      color: 'var(--brand)',
      upIsGood: true,
    },
  ]
  return (
    <div className="grid gap-3 md:grid-cols-3">
      {tiles.map((t) => {
        // A month still filling in would show as a false drop, so it is left off the line.
        const all = historyPoints(t.stat.history, month, knownMonths)
        const pts = complete ? all : all.slice(0, -1)
        const enough = realCount(pts) >= 2
        const delta =
          complete && t.stat.usualCents !== undefined ? t.stat.cents - t.stat.usualCents : undefined
        const good = delta === undefined ? undefined : t.upIsGood ? delta >= 0 : delta <= 0
        const share =
          t.key === 'kept' && complete && incomeCents > 0 && t.stat.cents >= 0
            ? Math.round((t.stat.cents / incomeCents) * 100)
            : undefined
        return (
          <section
            key={t.key}
            className={`${card} flex items-center justify-between gap-3 md:block`}
          >
            <div>
              <span className="flex items-center gap-1.5 text-[13px] text-ink-muted">
                <Icon name={t.icon} className="size-4" />
                {t.label}
                {!complete && ' so far'}
              </span>
              <span className="block font-serif text-[28px] font-semibold leading-9 tabular-nums">
                {formatDollars(t.stat.cents, { sign: t.key === 'kept' ? 'signed' : 'abs' })}
              </span>
              <div className="mt-1 flex flex-wrap gap-1.5">
                {delta !== undefined && delta !== 0 && (
                  <Chip tone={good ? 'good' : 'warn'} icon={delta > 0 ? 'up' : 'down'}>
                    {$(Math.abs(delta))} {delta > 0 ? 'above' : 'below'} usual
                  </Chip>
                )}
                {share !== undefined && (
                  <Chip tone="brand" icon="trophy">
                    {share}% of income
                  </Chip>
                )}
              </div>
            </div>
            {enough && (
              <div className="md:mt-3">
                <GapSpark
                  values={pts}
                  color={t.color}
                  width={140}
                  height={40}
                  label={`${t.label}, last ${pts.length} months`}
                />
              </div>
            )}
          </section>
        )
      })}
    </div>
  )
}
