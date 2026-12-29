import { useMemo } from 'react'
import { Link } from 'react-router'
import { useAccounts } from '../../api/hooks/accounts'
import { useCategoryIndex } from '../../api/hooks/categories'
import { useHome, useMonths } from '../../api/hooks/insights'
import { Banner } from '../../components/Banner'
import { PageHeader } from '../../components/EmptyState'
import { MonthNav } from '../../components/MonthNav'
import { Loading } from '../../components/ui'
import { WhoFilter } from '../../components/WhoFilter'
import { shortDate, today } from '../../lib/dates'
import { useMonthAndWho } from '../../lib/useMonthAndWho'
import { StoryCard } from '../story/StoryCard'
import { FirstRun } from './FirstRun'
import { InFocus } from './InFocus'
import { PaceCard } from './PaceCard'
import { QuickQuestions } from './QuickQuestions'
import { CategoryMeters, NeedsYou, Upcoming, Wins } from './Sections'
import { Tiles } from './Tiles'

export function Home() {
  const { month: urlMonth, who, setMonth, setWho } = useMonthAndWho()
  const months = useMonths()
  const accounts = useAccounts()
  const home = useHome(urlMonth, who)
  const { index } = useCategoryIndex()

  const list = months.data?.months
  const known = useMemo(() => (list ?? []).map((m) => m.month), [list])

  if (months.isPending || accounts.isPending || months.isError)
    return (
      <>
        <PageHeader title="Home" />
        <Loading query={months.isError ? months : accounts} />
      </>
    )

  if (known.length === 0)
    return (
      <>
        <PageHeader title="Home" />
        <FirstRun hasAccount={(accounts.data?.length ?? 0) > 0} />
      </>
    )

  const h = home.data
  const info = h ? list?.find((m) => m.month === h.month) : undefined
  const missing = [
    ...new Set(
      (info?.missingAccountIds ?? []).map(
        (id) => accounts.data?.find((a) => a.id === id)?.name ?? 'an unlisted account',
      ),
    ),
  ]
  const flowQuery = new URLSearchParams({
    ...(h ? { month: h.month } : {}),
    ...(who ? { who } : {}),
  }).toString()

  return (
    <>
      <PageHeader title="Home" />
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        {h ? (
          <MonthNav
            month={h.month}
            onChange={setMonth}
            min={known[0]}
            max={known[known.length - 1]}
          />
        ) : (
          <span />
        )}
        <WhoFilter value={who} onChange={setWho} />
      </div>
      {!h ? (
        <Loading query={home} />
      ) : (
        <div className="grid gap-3">
          <StoryCard />
          {!h.complete && (
            <Banner
              tone="warn"
              title="This month is still filling in"
              action={
                <Link to="/statements" className="text-sm font-medium text-brand">
                  Statements
                </Link>
              }
            >
              {missing.length > 0 ? `Waiting for statements from ${missing.join(', ')}.` : null}
              {info?.coveredThrough && ` Covered through ${shortDate(info.coveredThrough)}.`}
            </Banner>
          )}
          <InFocus home={h} />
          <QuickQuestions home={h} who={who} />
          <PaceCard home={h} streak={h.underUsualStreak} />
          <Tiles home={h} months={list ?? []} />
          <CategoryMeters home={h} index={index} flowQuery={flowQuery} />
          <div className="grid gap-3 lg:grid-cols-2 lg:[&>*:only-child]:col-span-2">
            {h.month === today().slice(0, 7) && <Upcoming home={h} index={index} />}
            <Wins home={h} index={index} />
          </div>
          <NeedsYou home={h} />
        </div>
      )}
    </>
  )
}
