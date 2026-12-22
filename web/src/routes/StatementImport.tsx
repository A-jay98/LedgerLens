import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useAccounts } from '../api/hooks/accounts'
import { importFileUrl, importRedactedUrl, useImport } from '../api/hooks/imports'
import { Banner } from '../components/Banner'
import { Chip } from '../components/Chip'
import { PageHeader } from '../components/EmptyState'
import { btn, btnPrimary, Loading, Pill } from '../components/ui'
import { shortDate } from '../lib/dates'
import { useMe } from '../session'
import { accountLabel } from './statements/AccountStatus'
import { BalanceSum } from './statements/BalanceSum'
import { CsvMapping } from './statements/CsvMapping'
import { explain } from './statements/help'
import {
  AccountPicker,
  BalanceForm,
  DiscardSheet,
  FlipBar,
  ForceSheet,
  OverlapBox,
  RetryButton,
} from './statements/ImportActions'
import { LinesList } from './statements/LinesList'

export function StatementImport() {
  const { id } = useParams()
  const nav = useNavigate()
  const q = useImport(id)
  const accounts = useAccounts()
  const me = useMe()
  const isAdmin = !!me.data?.isAdmin
  const [flipped, setFlipped] = useState<Set<number>>(new Set())
  const [sheet, setSheet] = useState<'force' | 'discard' | null>(null)

  if (!q.data)
    return (
      <>
        <PageHeader title="Statement" />
        <Loading query={q} />
      </>
    )
  const { import: imp, lines, suspects } = q.data
  const detail = q.data
  const account = accounts.data?.find((a) => a.id === imp.accountId)
  const e = explain(imp, isAdmin)
  const held = imp.status === 'needs_input' || imp.status === 'unbalanced'
  const canFlip = held && lines.length > 0 && imp.problem !== 'account_unknown'
  const toggle = (n: number) =>
    setFlipped((cur) => {
      const next = new Set(cur)
      if (!next.delete(n)) next.add(n)
      return next
    })
  const showBalances = imp.problem === 'balances_missing' || imp.status === 'unbalanced'
  const showSum =
    imp.openingCents !== undefined || imp.closingCents !== undefined || lines.length > 0

  return (
    <>
      <Link to="/statements" className="mb-2 inline-block text-sm text-brand underline">
        All statements
      </Link>
      <PageHeader title={imp.fileName}>
        {accountLabel(account)}
        {imp.periodStart && imp.periodEnd
          ? ` \u00b7 ${shortDate(imp.periodStart)} to ${shortDate(imp.periodEnd)}`
          : ''}
      </PageHeader>
      <div className="-mt-3 mb-4 flex flex-wrap items-center gap-2">
        <Pill tone={e.tone}>{e.label}</Pill>
        {imp.parserId.startsWith('amex') && (
          <Chip tone="warn" icon="alert">
            Beta: built from a sample
          </Chip>
        )}
        {imp.ocrUsed && (
          <Chip tone="warn" icon="alert">
            OCR: check the figures
          </Chip>
        )}
        {imp.parserId === 'csv' && <Chip>CSV: columns as you mapped them</Chip>}
      </div>

      <div className="flex flex-col gap-4">
        <Banner
          tone={
            e.tone === 'ok' ? 'ok' : e.tone === 'bad' ? 'bad' : e.tone === 'warn' ? 'warn' : 'info'
          }
          title={e.title}
        >
          {e.next}
          {imp.detail && imp.status !== 'committed' && <> {imp.detail}</>}
        </Banner>

        {imp.status === 'committed' && imp.reviewCount > 0 && (
          <Link to="/review" className={`${btnPrimary} inline-flex w-fit items-center`}>
            Review {imp.reviewCount} transactions
          </Link>
        )}
        {imp.gap && (
          <Banner tone="warn" title="This does not continue the previous statement">
            The opening balance differs from where the last statement ended, or a month is missing
            between them. Upload the missing statement; nothing is guessed.
          </Banner>
        )}

        {showSum && <BalanceSum imp={imp} kind={account?.kind} />}

        {held && imp.problem === 'account_unknown' && (
          <AccountPicker
            imp={imp}
            accounts={accounts.data ?? []}
            suggestedId={detail.suggestedAccountId}
          />
        )}
        {detail.csv && imp.problem === 'unknown_layout' && (
          <div className="rounded-lg border border-border bg-surface p-4">
            <CsvMapping detail={detail} />
          </div>
        )}
        {detail.csv && imp.problem !== 'unknown_layout' && imp.problem !== 'account_unknown' && (
          <details className="rounded-lg border border-border bg-surface p-4 text-sm">
            <summary className="cursor-pointer font-medium">Change the column mapping</summary>
            <div className="mt-3">
              <CsvMapping detail={detail} />
            </div>
          </details>
        )}
        {imp.problem === 'overlap' && <OverlapBox imp={imp} />}
        {showBalances && (
          <BalanceForm
            key={`${imp.openingCents}/${imp.closingCents}/${account?.kind}`}
            imp={imp}
            kind={account?.kind}
          />
        )}
        {imp.status === 'unbalanced' && canFlip && (
          <FlipBar
            imp={imp}
            flipped={flipped}
            suspects={suspects}
            lineCents={new Map(lines.map((l) => [l.lineNo, l.amountCents]))}
            onSelect={(n) => setFlipped(new Set(n))}
          />
        )}
        {held &&
          imp.problem !== 'account_unknown' &&
          imp.status !== 'unbalanced' &&
          accounts.data && (
            <details className="rounded-lg border border-border bg-surface p-4 text-sm">
              <summary className="cursor-pointer font-medium">Wrong account?</summary>
              <div className="mt-3">
                <AccountPicker imp={imp} accounts={accounts.data} />
              </div>
            </details>
          )}

        {lines.length > 0 && (
          <section aria-labelledby="lines-h" className="flex flex-col gap-2">
            <h2 id="lines-h" className="font-serif text-xl font-semibold">
              Lines read from the file
            </h2>
            <LinesList
              detail={detail}
              flipped={flipped}
              onToggle={imp.status === 'unbalanced' && canFlip ? toggle : undefined}
            />
          </section>
        )}

        <div className="flex flex-wrap items-center gap-2 border-t border-border pt-4">
          {imp.status !== 'queued' && imp.status !== 'committed' && (
            <RetryButton imp={imp} onNew={(nid) => nav(`/statements/${nid}`)} />
          )}
          <a className={`${btn} inline-flex items-center`} href={importFileUrl(imp.id)} download>
            Download the original
          </a>
          {isAdmin && (
            <a
              className={`${btn} inline-flex items-center`}
              href={importRedactedUrl(imp.id)}
              download
            >
              Download redacted layout
            </a>
          )}
          {isAdmin && imp.status === 'unbalanced' && (
            <button type="button" className={btn} onClick={() => setSheet('force')}>
              Import anyway…
            </button>
          )}
          {imp.status !== 'discarded' && (
            <button
              type="button"
              className={`${btn} text-danger`}
              onClick={() => setSheet('discard')}
            >
              Discard…
            </button>
          )}
        </div>
        {isAdmin && (
          <p className="text-xs text-ink-muted">
            The redacted layout is the file&apos;s text with names, digits and merchants masked, so
            a parser can be built from it without sharing the statement.
          </p>
        )}
      </div>

      {sheet === 'force' && <ForceSheet imp={imp} onClose={() => setSheet(null)} />}
      {sheet === 'discard' && (
        <DiscardSheet
          imp={imp}
          onClose={() => setSheet(null)}
          onDone={() => {
            setSheet(null)
            nav('/statements')
          }}
        />
      )}
    </>
  )
}
