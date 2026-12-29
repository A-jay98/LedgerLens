import { Link } from 'react-router'
import type { HomeSummary } from '../../api/hooks/insights'
import { Ring } from '../../components/Ring'
import { card } from '../../components/ui'
import { formatDollars } from '../../lib/money'

/**
 * The share of the month's spending that is certain: everything not still waiting on a person.
 * What the app filed by itself counts as certain (it is confident and one tap from undone); it is
 * shown on its own line so it is not mistaken for something a person confirmed.
 */
export function focusShare(f: HomeSummary['inFocus']) {
  if (f.spentCents <= 0) return 1
  return Math.min(1, Math.max(0, 1 - f.uncertainCents / f.spentCents))
}

export function InFocus({ home }: { home: HomeSummary }) {
  const f = home.inFocus
  const share = focusShare(f)
  const pct = Math.floor(share * 100)
  const sharp = f.uncertainCents === 0
  return (
    <section className={`${card} flex items-center gap-4`} aria-labelledby="home-focus">
      <Ring value={share} size={88} stroke={9} label={`${pct}% of this month is in focus`}>
        <span className="font-serif text-xl font-semibold tabular-nums">{pct}%</span>
      </Ring>
      <div className="min-w-0">
        <h2 id="home-focus" className="font-serif text-lg font-semibold">
          {sharp ? 'Fully in focus' : 'In focus'}
        </h2>
        <p className="m-0 text-sm text-ink-muted">
          {sharp ? (
            'Every charge this month is accounted for.'
          ) : (
            <>
              {formatDollars(f.uncertainCents, { sign: 'abs' })} is still a guess.{' '}
              <Link to="/review" className="font-medium text-brand">
                See which
              </Link>
            </>
          )}
        </p>
        {f.autoCents > 0 && (
          <p className="m-0 mt-1 text-sm text-ink-muted">
            {formatDollars(f.autoCents, { sign: 'abs' })} of it was filed for you.{' '}
            <Link to="/review?view=auto" className="font-medium text-brand">
              Take a look
            </Link>
          </p>
        )}
      </div>
    </section>
  )
}
