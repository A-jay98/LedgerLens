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
- **Income** is a one-off when it is not in a recurring series and its category's key is not `salary` (uncategorised income counts).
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
