# Statement parsers

## Amex Canada PDF (`amex_ca_pdf`) — beta

Built from Amex Canada's public sample statement (an instalment-plan account,
one cardholder), read as text. Not seen: a Cobalt statement, foreign-currency
lines, a second cardholder's section. It matches words and their order, never
columns, and every assumption is listed in the package comment of
`internal/statement/amexca`. In short:

- Opening/closing come from the `Previous Balance` / `New Balance` summary lines
  (sign flipped to the household convention); period from the first two full dates.
- Transaction years come from the closing date (December rows on a January
  statement get the previous year).
- Sections: `New Payments`, `New Transactions for <NAME>`, `Other Account
  Transactions`. `Plan It Installment` sections are skipped, so an account that
  moves money into or out of a plan will fail the balance gate instead of
  importing wrongly.
- Where a section prints a total, the rows must add up to it, otherwise the
  parse fails naming the section.
- Foreign-currency detail lines are ignored; the CAD amount on the main row is used.

If the balance gate fails on a real statement, export the redacted layout from
Admin and the parser can be adjusted.
