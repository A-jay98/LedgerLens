# Store receipts

A photo or PDF of a receipt splits its card charge by category. Code:
`internal/receipt` (reading, knows nothing about the household),
`internal/orders/receipt*.go` (categories, matching, splitting),
`web/src/routes/receipts`.

## Flow

```
upload -> reading -> [receipt.read job] -> done                (nothing in doubt)
                                        -> check -> done       (a person answered)
                                        -> failed              (unreadable, or a program is missing)
```

An accepted receipt becomes an online order (source `receipt`) with one line
per category, so the matching and splitting of [orders](imports.md) apply. The
charge is split at once if it is here, otherwise by the `orders` step when its
statement is imported. That needs exactly one charge that fits and no parts made
by a person; anything else is asked. A split that a person removes or changes stays
as they left it. Adding the receipt to that charge again brings it back.

A receipt is accepted without asking (setting `receipts.auto_accept`) only when
the items and tax add up to the total, no line was read with doubt, the shop and
day were found, every item has a category, and the charge it was added to, if
any, has the same amount.

## Reading

Everything runs on the server; no picture, item name or amount goes to an LLM.

- JPEG, PNG, HEIC (`heif-dec` from libheif) or PDF, up to 20 MB. A PDF with text
  is read from its text, a scanned one page under page.
- The paper is found, straightened and evened out, then read by tesseract. When
  the result does not add up it is read again in other ways, and the readings are
  combined line by line until the sums work.
- A saving line (`TPD/<item number>`) comes off the item it names, else the one
  before it. `2 @ 5.49` is checked against the line's price.
- Tax goes to the items that carry its letter, using the printed breakdown.
- Whatever does not add up is shown as an amount that is not on the list; it is
  never spread over the other items quietly.

Uploads are untrusted: sizes are checked before anything is decoded, converted or
drawn, and each program runs with limits on time, memory and output. A receipt
whose job dies is marked failed; adding the same file again reads it again.

Best input first: a PDF or screenshot from the shop's own app or site, then a
flat photo in even light with all four edges showing. Long receipts in bad light
are the ones most likely to need a correction.

## Categories

1. What the household chose before: by the shop's item number, or by name at any shop.
2. A guess: words tills print (`PAPER TWL`, `TOOTHP`), then, at a food shop that
   prints tax letters, an item without one is groceries. Deposits and eco fees
   follow the item before them.

Only a receipt a person saved teaches the first list; guesses do not.

## Estimates for trips without a receipt

A charge at a shop where the household has saved receipts, but with no receipt of its own, is split by
category in the proportions of those receipts (`internal/orders/estimates.go`, pipeline step `estimates`,
after `orders`). Deterministic; no LLM.

- The parts have source `estimate` and show as an estimate in the transaction list and sheet. They are
  never exact: a receipt for the charge replaces them, as do parts a person makes.
- Never estimated: a charge whose category a person chose, one with parts from a person or a receipt, one
  with a proposed or confirmed order, one whose estimate a person removed (`txn.estimate_declined`,
  also set whenever a person edits its parts), or one under `estimates.min_charge_cents`.
- Too little history (fewer than `estimates.min_receipts` receipts within `estimates.lookback_days`, or
  none with a category): the charge is left as it was. When history runs short, or `estimates.enabled` is
  turned off, existing estimates are removed on the next pass.
- Categories under 3% of the shop's spending are left out and at most 8 parts are made; parts add up to the
  charge to the cent, with the charge's sign (refunds work), and shared spending follows the charge.
- `GET /insights/estimates?month=&personId=` gives `spentCents`, `estimatedCents`, `charges` and `share`
  for a month. `DELETE /transactions/{id}/estimate` removes one estimate for good.
