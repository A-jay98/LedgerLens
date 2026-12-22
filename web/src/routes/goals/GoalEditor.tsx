import { useId, useState } from 'react'
import { useCategoryIndex } from '../../api/hooks/categories'
import { type Goal, type GoalWrite, useDeleteGoal, useSetGoal } from '../../api/hooks/goals'
import { CategoryPicker } from '../../components/CategoryPicker'
import { Segmented } from '../../components/Segmented'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input } from '../../components/ui'
import { formatMoney, parseMoney } from '../../lib/money'

/** What the sheet edits: an existing goal, or a draft (a suggestion or a blank). */
export type Draft = { id?: string } & GoalWrite

export const draftOf = (g: Goal): Draft => ({
  id: g.id,
  kind: g.kind,
  categoryId: g.categoryId,
  targetPct: g.targetPct,
  targetCents: g.targetCents,
})

export function GoalEditor({
  draft,
  goals,
  onClose,
}: {
  draft?: Draft
  goals: Goal[]
  onClose: () => void
}) {
  return (
    <Sheet open={!!draft} onClose={onClose} title={draft?.id ? 'Edit goal' : 'New goal'}>
      {draft && <Form draft={draft} goals={goals} onClose={onClose} />}
    </Sheet>
  )
}

function Form({ draft, goals, onClose }: { draft: Draft; goals: Goal[]; onClose: () => void }) {
  const set = useSetGoal()
  const del = useDeleteGoal()
  const { index } = useCategoryIndex()
  const fieldId = useId()
  const [kind, setKind] = useState(draft.kind)
  const [categoryId, setCategoryId] = useState(draft.categoryId)
  const [pct, setPct] = useState(draft.targetPct ? String(draft.targetPct) : '')
  const [amount, setAmount] = useState(
    draft.targetCents ? formatMoney(draft.targetCents, { sign: 'abs' }).replace('$', '') : '',
  )
  const existing = !!draft.id

  const pctN = /^\d{1,3}$/.test(pct.trim()) ? Number(pct) : Number.NaN
  const cents = parseMoney(amount)
  const valid =
    kind === 'kept_pct'
      ? Number.isInteger(pctN) && pctN >= 1 && pctN <= 100
      : !!categoryId && cents !== undefined && cents >= 1

  const replaces =
    !existing &&
    (kind === 'kept_pct'
      ? goals.some((g) => g.kind === 'kept_pct')
      : goals.some((g) => g.kind === 'category_cap' && g.categoryId === categoryId))

  const save = () => {
    const body: GoalWrite =
      kind === 'kept_pct' ? { kind, targetPct: pctN } : { kind, categoryId, targetCents: cents }
    set.mutate(body, { onSuccess: onClose })
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid) save()
      }}
    >
      {!existing && (
        <Segmented
          label="Goal type"
          value={kind}
          onChange={setKind}
          options={[
            { value: 'kept_pct', label: 'Keep a share' },
            { value: 'category_cap', label: 'Cap a category' },
          ]}
        />
      )}
      {kind === 'kept_pct' ? (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={fieldId} className="text-sm font-medium">
            Share of income to keep each month (%)
          </label>
          <input
            id={fieldId}
            className={`${input} w-28`}
            inputMode="numeric"
            value={pct}
            onChange={(e) => setPct(e.target.value)}
          />
          <p className="text-xs text-ink-muted">
            Kept = (income − spending) ÷ income. Whole numbers from 1 to 100.
          </p>
        </div>
      ) : (
        <>
          {existing ? (
            <p className="text-sm">
              Cap for <strong>{index.path(categoryId)}</strong>
            </p>
          ) : (
            <>
              <CategoryPicker
                value={categoryId}
                onChange={setCategoryId}
                kind="spend"
                allowGroups
              />
              {categoryId && (
                <p className="text-sm text-ink-muted">
                  Selected: <strong className="text-ink">{index.path(categoryId)}</strong>
                </p>
              )}
            </>
          )}
          <div className="flex flex-col gap-1.5">
            <label htmlFor={fieldId} className="text-sm font-medium">
              Monthly cap ($)
            </label>
            <input
              id={fieldId}
              className={`${input} w-36`}
              inputMode="decimal"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
            <p className="text-xs text-ink-muted">
              Counts the category and everything under it, refunds netted.
            </p>
          </div>
        </>
      )}
      {replaces && (
        <p role="status" className="text-sm text-warn">
          {kind === 'kept_pct' ? 'A keep goal' : 'This category'} is already set; saving replaces
          its target.
        </p>
      )}
      <ErrorLine error={set.error ?? del.error} />
      <div className="flex flex-wrap items-center gap-2">
        <button type="submit" className={btnPrimary} disabled={!valid || set.isPending}>
          {existing ? 'Save' : 'Add goal'}
        </button>
        <button type="button" className={btn} onClick={onClose}>
          Cancel
        </button>
        {draft.id && (
          <button
            type="button"
            className={`${btn} ml-auto text-danger`}
            disabled={del.isPending}
            onClick={() => del.mutate(draft.id as string, { onSuccess: onClose })}
          >
            Remove goal
          </button>
        )}
      </div>
    </form>
  )
}
