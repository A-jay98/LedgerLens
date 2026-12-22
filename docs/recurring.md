# Recurring charges and Bills

`internal/recurring`: the third step of the after-import pipeline (categorise, links, **recurring**, llm) and the Bills API (`GET /insights/bills`, `PATCH /recurring/{id}`). Constants are in `detect.go`.

## Detection (`Run`, whole household, idempotent)

- **Input**: the last 13 months of spending and fees (money out) and income (money in) per merchant and account. Transfers, card payments, refunds and interest never form a series. Splits are ignored: the whole transaction counts.
- **Cadence**: weekly 7 days (±1), biweekly 14 (±2), monthly, quarterly, yearly by calendar (±3 days, month-end clamped: 31 Jan, 28 Feb, 31 Mar). Hits needed: 3, yearly 2. Each charge is compared with the one before it in its series, so extra off-cycle charges are skipped.
- **Amount**: each charge within 15 % of the one before it. A merchant charging two amounts is two series; a price rise above 15 % in one step starts a new series. Exception: a charge whose category is under **Home** (key `home.*`) may vary freely, only its dates must be regular (utilities).
- **Density**: a series must hold at least half of the merchant's charges between its first and last date; a daily coffee or a transit fare is not a bill.
- **Known gaps**: twice-a-month charges (1st and 15th) have no cadence of their own and may show as a biweekly series; a stored series the user fixed the kind of that is no longer found keeps its status.
- **One missed cycle is bridged** once a series has 3 charges, so a lapse that came back stays one series. Two in a row end it.
- **Kind**: `income` for money in; `subscription` when the latest charge's category is under Subscriptions (key `subscriptions.*`); otherwise `bill`. A kind the user sets wins (`kind_source = user`).
- **Price change**: the latest step of more than 2 % between consecutive charges sets `previous_cents` and `changed_on`. The API reports `changeCents` (positive = dearer) for 180 days.
- **New**: three charges or fewer (first seen within two cycles of the latest).
- **Next date**: last date plus one cycle, on the usual day of the month.
- **Missed** (computed on read, same condition in Home's `missedBills`): active bill or subscription, next date plus 5 days passed, **and** a committed statement of that account covers that day. Otherwise a late statement would look like a missed bill.
- **Ended**: set by `Run` when two cycles are missed under the same condition; an ended series comes back to `active` when a charge arrives.
- **Cancelled / dismissed** are set by the user and kept. A new charge on a cancelled series reactivates it and sets `reactivated`, which stays until the user changes the series. Dismissed ones stay dismissed. A stored series that is no longer found is deleted unless the user had a say (kind, cancelled, dismissed).

## Bills

- `fixedMonthlyCents`, `subscriptionsMonthlyCents`, `steadyIncomeCents`: active series, per month (weekly × 52/12, biweekly × 26/12, quarterly ÷ 3, yearly ÷ 12).
- `upcoming`: next 30 days, the same query as Home's `upcoming` without its limit of 5.
- `split`: the month Home shows by default; spending parts that belong to a bill series, a subscription series, or neither (`flexible`). Dismissed series count as flexible. Refunds net.
- `series`: active, then ended, cancelled, dismissed; biggest monthly first. `history` is the last 12 amounts, oldest first.
- `personId` filters by the person of a series' latest transaction.
