# Importing statements

How a file becomes transactions, and when it does not. Code: `internal/imports`
(logic), `internal/httpapi/{uploads,imports}.go` (mapping), queries in
`internal/db/queries/imports.sql`.

## The rule

An import adds nothing to the ledger unless **opening + sum(lines) = closing,
to the cent**, in the household's sign (money out and money owed are negative,
for every account kind). Parsers convert from a card's convention; nothing here
knows about it. The database repeats the check: `import_committed` refuses a
committed import that does not balance unless it was forced with a reason.

## Flow

```
upload -> queued -> [import.parse job]
  extract -> best parser -> parse -> stage lines -> match account
  -> balances -> gate -> overlap -> commit
```

| Status | Problem | Meaning | Way out |
|---|---|---|---|
| `queued` | | waiting for, or in, the job | |
| `needs_input` | `unknown_layout` | no parser recognises the file | admin downloads the redacted layout; `retry` after a parser exists |
| `needs_input` | `account_unknown` | account not found or ambiguous | `resolve` with `accountId` |
| `needs_input` | `balances_missing` | no opening and/or closing balance | `resolve` with `openingCents` / `closingCents` |
| `needs_input` | `overlap` | period overlaps a committed import by more than a day and would add lines | `resolve` with `allowOverlap` |
| `unbalanced` | `unbalanced` | lines do not add up; **nothing is in the ledger** | `resolve` (`flipLines`, balances), admin `force`, `discard` |
| `failed` | `unreadable`, `parse_error`, `currency` | a code; never a retry loop | `retry` |
| `committed` | | transactions added | `discard` removes them |
| `discarded` | | dropped; the file is kept | `retry` makes a new import of the file |

A job that fails only for infrastructure reasons (database, blob store) is
retried by River; every file-level problem is recorded on the import and the
job succeeds.

## Details that matter

- **Upload**: raw body, 20 MB (`imports.MaxUploadBytes`); only this route lifts
  the global 1 MB cap. SHA-256 per household: the same bytes return the live
  import, whatever its state. The blob is written before the rows.
- **Account**: explicit (`accountId`); else institution (case-insensitive;
  an account with no institution matches any) plus last 4; else the only account
  of that kind whose `parser_id` is this parser. The last rule skips accounts
  whose known last 4 differs from the statement's, so a second card is never
  silently filed under the first. An account remembers the parser of its first
  commit.
- **Balances**: statement, else what the person entered, else the opening from
  the latest committed import ending before this period (`previous`). A closing
  balance is never inferred. `gap` is set when the opening differs from that
  import's closing, or more than a day separates them; a missing month shows up
  as `unbalanced` rather than being papered over.
- **Overlap** is judged inside the commit transaction, so two files of one
  account cannot slip past each other. It only applies when the file would add
  lines: a re-export of a statement that is already in commits and adds nothing.
- **Fingerprint** of a line = SHA-256 over account id, posting date, amount,
  normalised merchant key and the line's ordinal among identical lines of its
  file. Two identical purchases on one day are two transactions; the same
  statement read from another file produces the same fingerprints and adds
  nothing. A fingerprint the household already has is skipped.
- **Commit** runs in one transaction under a per-account advisory lock: gate,
  overlap, merchants upserted, transactions inserted, audit, and a
  `pipeline.after_import` job (only if something was added).
- **Discard** removes the import's transactions, except those another committed
  import of the account also covers: they move to it, so a duplicate import
  never leaves a hole.
- **Force** (admin): commits an `unbalanced` import with a reason. The reason,
  the user and the difference are kept on the import and in the audit trail.
- **Resolve** keeps the staged lines, so flipped signs and a chosen account
  survive; it does not read the file again. `retry` does, and clears what the
  person entered.
- **Initial kind**: the statement's hint if valid; else out = `spend`, in =
  `refund` on a card and `income` elsewhere. Categorising refines it.

## What is never logged or stored in errors

Descriptors, amounts, names and file contents stay out of logs, job arguments,
audit rows and error text. A parser error is shown to the person only as a
generic sentence, unless the error implements `imports.UserDetailer`
(`UserDetail() string`), whose text a parser author promises is safe: a section
name, not a line.

## The pipeline after a commit

Each commit inserts its own `pipeline.after_import` job on the single-worker
`pipeline` queue (River's uniqueness cannot be used: it must include `running`,
which would drop a commit made while a pass runs). A pass first cancels the same
household's waiting jobs, since whatever they cover has committed already, then
runs its steps. A commit during a pass therefore gets a pass of its own
afterwards. See `internal/pipeline`.

## Not in this task

`/statements` (reminders) is not part of this task.

## OCR for scans

`import.parse` extracts with `statement.FileExtractor`. If the PDF has pages
without text (`statement.NeedsOCR`) and setting `flag.ocr` (default on) is set,
it enqueues `import.ocr` on the `ocr` queue (one worker) and leaves the import
`queued`. `import.ocr` runs the same steps (`Service.ProcessOCR`) with
`statement.OCRExtractor`, which reads only the pages that have no text and are
not blank:

- `pdfinfo` for the page count and sizes; a page that is blank at 36 dpi is skipped.
- `pdftoppm -r 300 -gray -png` one page at a time (lower dpi if the page would
  exceed 40 megapixels, refused under 100 dpi), then `tesseract --psm 6 -c
  preserve_interword_spaces=1` with `OMP_THREAD_LIMIT=2`. The page image is
  deleted at once; the working directory is private under `os.TempDir()`.
- At most 30 pages need OCR (else unreadable, "split it"). Each child process
  has a 2-minute limit, the file 9 minutes (the job 10); children run in their
  own process group and the group is killed on timeout. Output is size-capped.
  There is no memory limit beyond the pixel cap.
- `import.ocr_used` is set when any page was read this way. A misread digit fails
  the balance gate like any other parse error.
- Flag off: a fully scanned PDF is held `failed/unreadable` with a detail that
  says why; a mixed PDF is parsed from its text pages (the balance gate catches
  missing pages). Tools missing when `import.ocr` runs: the import fails with
  "OCR is not available on this server". After 3 failed attempts the import is
  failed with "Reading the scan failed", never left queued.

## CSV

A CSV is never matched by layout. It is read with the `csvProfile` saved on its
account (`internal/statement/csvfile`); the person maps the columns once.

- No profile for the account (or, with no account chosen, none that reads the
  file): `needs_input/unknown_layout`. With no account chosen and mappings that
  read the file, the account is only taken when the file's card column (last
  four digits, all cells equal) matches exactly one of them; otherwise
  `account_unknown`, and `GET /imports/{id}` gives `suggestedAccountId` (the
  only fitting account) to pre-select. Nothing is filed unasked.
  For `unknown_layout`, `GET /imports/{id}` carries `csv`:
  the first rows and a pre-filled guess from English header names and the data's
  shape. The guess is only a pre-fill. Day/month ambiguity leaves
  `guess.dateFormat` empty; the person picks.
- `POST /imports/{id}/resolve` with `csvProfile` (and `accountId` if none yet)
  saves the profile on the account, clears what was read and queues the import.
  The same works while a CSV is `unbalanced`, to correct a wrong mapping.
- A mapping that does not fit the file goes back to `unknown_layout` with a
  sentence naming the row, never its content.
- A running-balance column gives opening and closing (file order and the sign of
  card balances are worked out from how the balances chain). Without one, the
  usual balance questions apply.
- A `currencyColumn` holding anything but CAD fails the import as `currency`.
- Dates are explicit Go layouts using unpadded fields (`2006-1-2`, `2/1/2006`).
- Gap warnings for a CSV rest on balances only: its period is its first to last
  line, so the days between files mean nothing.

## Statement parsers

### Amex Canada PDF (`amex_ca_pdf`) — beta

Built from Amex Canada's public sample statement (an instalment-plan account,
one cardholder), read as text. Not seen: a statement from another Amex card product, foreign-currency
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

## CIBC and Wealthsimple

No PDF parser exists for either bank: no public sample statement or
open-source parser with the real wording was found (searched 2026-12-22), and a
layout is not guessed. Both import today through OFX/QFX or CSV.

What the sources say, none of it from the banks' own samples:

| Bank / account | Source | Claim | Used as |
|---|---|---|---|
| CIBC credit card CSV | credit-wise PR 3 (M4DF1R3), expenseflow.ca | no header, `yyyy-mm-dd`, debit and credit columns, card last 4 in column 5 | preset `date, description, debit, credit, card` |
| CIBC chequing CSV | expenseflow.ca (Date, Description, Debit, Credit) | four columns | preset `date, description, debit, credit` (headerless only) |
| CIBC OFX/QFX | capyparse.com | offered next to CSV in "Download Transactions", about 13 months back | the OFX parser, no CIBC-specific code |
| Wealthsimple chequing CSV | Wealthsimple help ("Request a custom statement"); finman.money | date and time, payee, amount, currency, notes; older layouts `transaction_date, activity_sub_type, net_cash_amount` and `date, transaction, description, amount, balance, currency` | header-name guesses only |
| Wealthsimple credit card CSV | bank-to-ofx README | direction comes from a `type` column, not the amount's sign | not handled; the mapping form shows the file |

Wealthsimple sources disagree on the CSV columns, so presets are pre-fills the
person confirms once per account (saved on the account). The chequing CSV is
reported to have no running balance, so the balance questions may apply.
