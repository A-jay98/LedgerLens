# Insights: how the numbers are made

Code: `internal/insights` (`stats.go` holds every constant). Every total comes from the `txn_part` view, so splits, refunds and transfers are decided in one place. All queries filter on `household_id`; a `personId` must belong to the household (otherwise `invalid_value`) and filters every number.

## Signs and units

Money is `int64` cents. The API reports spending and income as **positive** numbers (`out` 45000 = $450 spent); a refund reduces spending, so a category or month can be negative. Income is `flow = 'in'`, spending `flow = 'out'`, `none` (transfers, card payments) counts for nothing. A refund counts in the month it posts. Spending and income are rolled up to **top-level categories** for Home and Trends; Flow returns each category's own direct spend so the client can roll the tree up.

## Months and completeness

- `GET /months` lists months that have any transaction, **oldest first**.
- An account takes part in a month when it is not archived and its first committed import starts on or before the month's last day (`COALESCE(period_start, period_end)`). It covers the month when its latest committed `period_end` reaches the last day (gaps between imports are not looked at).
- A month is **complete** when at least one account takes part and all of them cover it. `missingAccountIds` are those that do not; `coveredThrough` is the latest day every participating account reaches (capped at month end).
- Default month: the latest month at least one account covers, else the latest with data, else the current month (UTC).
- Completeness is never person-filtered (it is about statements, not people), and `months` is too.

## Usual, pace, projection

- **usual** = median of up to 6 earlier complete months; absent with fewer than 2. Median of an even count is the mean of the middle two, rounded half up.
- **Usual by day** = median over those months of cumulative spending through the same day (a shorter month counts through its last day).
- **Pace day** = month end when complete, else the last day with any transaction in the month (not person-filtered).
- **Projection** = spent ÷ usual-by-day × usual month, rounded half up. Only from day 5, only while incomplete, and only when spent > 0 and usual-by-day > 0.
- `history`: calendar months, oldest first, this one last, up to 7, starting no earlier than the first month with data.
- `categories` on Home: top-level categories (nil id = uncategorised) with spending this month or a usual above 0, biggest first.

## One-offs, steady lines (Trends)

- A **spending part** is a one-off when it is at least the larger of $500 and 2 × the median month of its top-level category (median over all complete months, zeros included; uncategorised: $500) and is not in a recurring series (`recurring_txn`).
- **Income** is a one-off when it is not in a recurring series and its category's key is not `income.salary` (the key the household seed gives Salary; uncategorised income counts).
- `oneOffInCents` / `oneOffOutCents` are inside `inCents` / `outCents`. **Steady** = median of (value − one-offs) over the last up-to-6 complete months up to and including that month; absent with fewer than 2, and an incomplete month shows the last complete months' value.
- The window ends at the latest month with data and is `months` long (3 to 36, default 12) but never starts before the first month with data. Category `usualCents` is relative to the last month of the window.

## Wins (Home, complete months only)

Per top-level category, first that applies; top 3 by `savedCents`:
1. `lowest_in_months`: strictly lower than each of the previous N−1 complete months, N ≥ 3 (looks back at most 12). Saved = lowest of those − this month.
2. `streak_under_usual`: under its own usual this month and the month(s) before, at least 2 in a row. Saved = usual − this month.
3. `under_usual`: usual − this month is at least 10 % of usual **and** at least $10.

`underUsualStreak`: complete months in a row (ending at the month, or the latest complete one before it) whose total spending is under that month's own usual.

## Needs you

`review` = transactions waiting in Review; `heldImports` = imports `needs_input` or `unbalanced`; `dueStatements` comes from `Config.DueStatements` (0 until reminders exist); `missedBills` = active bills/subscriptions whose `next_on` is more than 5 days past. `upcoming` = active bills/subscriptions due in the next 30 days (at most 5), category and person taken from the series' latest transaction.

Notes: `review`, `heldImports` and `dueStatements` ignore the person filter (they are household to-dos). A category with no spend, or net-negative after a refund, can still win "lowest in N months". The pace day counts any transaction, transfers included.

## Goals, streaks, badges

Code: `internal/insights/goals.go` (constants at the top). Household-wide: the person filter does not apply. Everything is computed on read from `txn_part`; only the targets are stored (`goal`, one row per kind and category). Streaks and badges look at **complete months** only (see Months and completeness) and, like `streakUnder`, count complete months with data in a row (a month with no transactions at all is skipped, not a break). With no complete month every badge is unearned with 0 % progress and every streak is 0.

- **Kept %** of a month = (income − spending) × 100 ÷ income, rounded down; absent when income is 0 or less. `GET /goals` gives `keptHistory` for the last 6 complete months up to the requested one; `hit` is set only when a kept % goal exists (kept % ≥ target).
- **Goal progress** is for the requested month, complete or not: a kept % goal's `actualPct`, a cap's `actualCents` = spending in the category and everything below it (refunds net, positive number). A cap goal may name any spending category at any depth (income and other households' categories are `invalid_value`).
- **Suggestions** (only for goals not set): kept % = median kept % of the last up-to-6 complete months (needs 3), rounded down to a multiple of 5, at least 5. Cap = median monthly spending of the category (subtree, zeros included) over the same months minus 5 %, rounded down, for spending categories with spending in at least 3 of them, biggest median first, at most 8.
- **Changes**: only when the requested month and the one before are both complete. Per category, spending booked to it directly (each transaction once), this month minus last month (positive = spent more), skipping 0; the 5 largest by size. Uncategorised is left out.

Streaks (`current` of `target`), as of the latest complete month at or before the requested one:

| Key | Counts complete months in a row where | Target |
|---|---|---|
| `months_under_usual` | total spending is under that month's own usual (as Home's `underUsualStreak`) | 6 |
| `caps_kept` | every category cap goal is met (spending ≤ target; 0 while no cap exists). Today's targets are applied to past months | 6 |
| `statements_on_time` | the month has at least one committed statement ending in it and every one reached the app within 5 days of its period end (`import.created_at`) | 12 |

Badges (`progressPct` = months so far ÷ months needed, capped at 100; `isNew` = earned as of the latest complete month but not as of the complete month before it):

| Key | Earned when |
|---|---|
| `under_usual` | `months_under_usual` ≥ 4 |
| `cap_keeper` | `caps_kept` ≥ 3 |
| `keeper` | kept % ≥ 25 in at least 3 of the last 12 complete months |
| `clean_inbox` | at least one transaction exists and none has waited in Review for more than 7 days. Progress when not earned: share of the waiting items that are within the week |
| `on_time` | `statements_on_time` ≥ 3 |
| `sub_sleuth` | a subscription series is `ended` or `cancelled` |
| `six_under` | `months_under_usual` ≥ 6 |
| `year_of_keeping` | 12 complete months in a row with income above spending |

`clean_inbox` and `sub_sleuth` read the current state (nothing records when they were earned), so they are never `isNew`.

## The monthly story

Code: `internal/insights/story.go`; tables: `story_play` (one row per person and month). Nothing here uses a model.

- **When**: a month is playable once it is complete (see Months and completeness). Before that the story is `not_ready`, shows no numbers and refuses guesses.
- **Players**: household people who have a login. A person without one never blocks anything; a one-person household just sees how far off the guess was (`verdict: pending`).
- **Guess**: total spending of the month (positive, refunds netted). Set once, never changed, and only while the person's story is not finished.
- **Hidden until played**: the actual spending, kept, usual and dare offers appear only after the caller has guessed or finished (skipped). A partner's guess is returned only then too; before that the API says only that they have guessed.
- **Verdict**: needs at least two visible guesses. Closest to the actual wins; equal distances tie.
- **Uncertain months**: `inFocusPct` is the share of the month's spending not waiting in Review and not estimated from past receipts. Below 90 the month is `approximate`: the verdict is `unsure` (no winner) and the guess badge cannot be earned.
- **Dares** (for the next month), computed from the finished month: keep at least the next multiple of 5 above this month's kept %, spend under 95 % of this month rounded down to $10, or the top spending category under 90 % of itself rounded down to $5. A dare needs the person's guess first (its numbers would give away the actual). It is `running` until its month is complete, then `done` or `missed` (`unknown` without income for keep %).
- **Badges** (per person, in `GET /goals` next to the household ones): `good_guess` (a guess within 5 % of the actual on a certain month), `dare_done` (a dare finished), `storyteller` (story finished in 3 complete months in a row). `isNew` as for the others.
