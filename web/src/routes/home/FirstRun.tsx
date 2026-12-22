import { Link } from 'react-router'
import { Icon, type IconName } from '../../components/Icon'
import { btnPrimary, card } from '../../components/ui'

/** Shown until the ledger has a month: add an account, upload a statement, see the month. */
export function FirstRun({ hasAccount }: { hasAccount: boolean }) {
  const steps: { icon: IconName; title: string; done: boolean; to: string; action: string }[] = [
    {
      icon: 'wallet',
      title: 'Add an account',
      done: hasAccount,
      to: '/household',
      action: 'Add account',
    },
    {
      icon: 'upload',
      title: 'Upload a statement',
      done: false,
      to: '/statements',
      action: 'Upload',
    },
  ]
  const current = steps.findIndex((s) => !s.done)
  return (
    <section className={`${card} mx-auto max-w-xl`} aria-labelledby="home-first">
      <h2 id="home-first" className="font-serif text-[22px] font-semibold leading-7">
        Two steps to your first month
      </h2>
      <ol className="mt-4 divide-y divide-border">
        {steps.map((s, i) => (
          <li key={s.title} className="flex items-center gap-3 py-3">
            <span
              className={`grid size-9 shrink-0 place-items-center rounded-full ${
                s.done ? 'bg-brand text-on-brand' : 'bg-brand-soft text-brand'
              }`}
            >
              <Icon name={s.done ? 'check' : s.icon} className="size-5" />
            </span>
            <span className="flex-1 text-sm font-medium">
              <span className="sr-only">{s.done ? 'Done: ' : `Step ${i + 1}: `}</span>
              {s.title}
            </span>
            {!s.done && i === current && (
              <Link to={s.to} className={`${btnPrimary} inline-flex items-center`}>
                {s.action}
              </Link>
            )}
          </li>
        ))}
      </ol>
    </section>
  )
}
