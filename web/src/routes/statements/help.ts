import type { Import } from '../../api/hooks/imports'

export type Tone = 'ok' | 'warn' | 'bad' | 'idle'

export type Explained = {
  tone: Tone
  /** Short label for chips and lists. */
  label: string
  /** What happened, in plain words. */
  title: string
  /** What to do next. Always present for a held import. */
  next: string
}

const isCsv = (name: string) => /\.csv$/i.test(name)

/**
 * The one place that turns an import's status and problem into words. Every held state says
 * what happened and what to do next, so a person never faces a bare code.
 */
export function explain(i: Import, isAdmin: boolean): Explained {
  const admin = isAdmin
  switch (i.status) {
    case 'queued':
      return {
        tone: 'idle',
        label: 'Reading',
        title: 'Reading your statement',
        next: 'This takes a few seconds. This page updates by itself.',
      }
    case 'committed':
      return {
        tone: 'ok',
        label: 'Imported',
        title: 'Balanced to the cent and imported',
        next: i.reviewCount > 0 ? `${i.reviewCount} transactions need a category.` : 'All set.',
      }
    case 'discarded':
      return {
        tone: 'idle',
        label: 'Discarded',
        title: 'Discarded',
        next: 'Its transactions were removed. The file is kept. "Read again" starts a new import of it, and opens that.',
      }
    case 'unbalanced':
      return {
        tone: 'bad',
        label: 'Does not balance',
        title: 'Nothing was imported: the lines do not add up to the statement',
        next: 'Check the opening and closing balances below. If one line has the wrong sign, flip it. If the statement itself is what it is, an admin can import it anyway with a reason.',
      }
    case 'failed':
      switch (i.problem) {
        case 'unreadable':
          return {
            tone: 'bad',
            label: 'Unreadable',
            title: 'This file has no text we can read',
            next: 'It is probably a scan or a picture. Scanned statements cannot be read yet. Download the statement from your bank\u2019s website instead (the PDF, or an OFX/QFX or CSV export) and upload that.',
          }
        case 'currency':
          return {
            tone: 'bad',
            label: 'Currency',
            title: 'This statement is in a currency this account does not use',
            next: 'Only one currency per account is supported. Check that you picked the right account, then use "Read again".',
          }
        default:
          return {
            tone: 'bad',
            label: 'Could not read',
            title: 'The file could not be read',
            next: admin
              ? 'Try "Read again". If it fails again, download the redacted layout below so the parser can be fixed, and meanwhile import by OFX/QFX or CSV.'
              : 'Try "Read again". If it fails again, ask an admin to download the redacted layout, and meanwhile import by OFX/QFX or CSV from your bank.',
          }
      }
    case 'needs_input':
      switch (i.problem) {
        case 'unknown_layout':
          return {
            tone: 'warn',
            label: 'Unknown layout',
            title: isCsv(i.fileName)
              ? 'This CSV needs its columns mapped'
              : 'We do not recognise this statement\u2019s layout yet',
            next: isCsv(i.fileName)
              ? 'Say what each column holds below: at least the date, the description and the amount. This is asked once per account; the mapping is saved, so next month\u2019s CSV imports by itself.'
              : admin
                ? 'Nothing was imported and the file is kept. Download the redacted layout below (names, digits and merchants are masked) so a parser can be written. Meanwhile, export OFX/QFX or CSV from your bank, which imports without a parser.'
                : 'Nothing was imported and the file is kept. Ask an admin to download the redacted layout so a parser can be written. Meanwhile, export OFX/QFX or CSV from your bank, which imports without a parser.',
          }
        case 'account_unknown':
          return {
            tone: 'warn',
            label: 'Which account?',
            title: 'Which account is this statement for?',
            next: 'Pick the account below. It will remember this layout next time. No account yet? Add one under Household first.',
          }
        case 'balances_missing':
          return {
            tone: 'warn',
            label: 'Balances needed',
            title: 'The statement does not state its balances',
            next: 'Enter the opening and closing balance from your statement below. They are needed to prove the lines are complete.',
          }
        case 'overlap':
          return {
            tone: 'warn',
            label: 'Overlaps',
            title: 'This period overlaps a statement you already imported',
            next: 'If this is a corrected or wider version, confirm below: lines already in the ledger are skipped, never doubled. Otherwise discard it.',
          }
        default:
          return {
            tone: 'warn',
            label: 'Needs you',
            title: 'This statement needs something from you',
            next: 'Use the options below, or discard it.',
          }
      }
  }
}

/** Chip label and tone for lists. */
export const statusChip = (i: Import, isAdmin = false) => {
  const e = explain(i, isAdmin)
  return { tone: e.tone, label: e.label }
}

/** Held means a person has to act. */
export const isHeld = (i: Import) =>
  i.status === 'needs_input' || i.status === 'unbalanced' || i.status === 'failed'

export const ACCEPTED = ['.pdf', '.ofx', '.qfx', '.csv']
export const MAX_BYTES = 20 * 1024 * 1024

/** Why a file cannot be uploaded, or undefined when it can. */
export function fileProblem(f: { name: string; size: number }): string | undefined {
  const lower = f.name.toLowerCase()
  if (!ACCEPTED.some((e) => lower.endsWith(e)))
    return 'Only PDF, OFX/QFX and CSV statements can be read.'
  if (f.size > MAX_BYTES) return 'This file is over 20 MB.'
  if (f.size === 0) return 'This file is empty.'
  return undefined
}
