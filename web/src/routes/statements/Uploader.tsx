import { useQueryClient } from '@tanstack/react-query'
import { type ReactNode, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { type Import, useImports } from '../../api/hooks/imports'
import { invalidate, K, LEDGER } from '../../api/hooks/keys'
import { Banner } from '../../components/Banner'
import { Icon } from '../../components/Icon'
import { btnPrimary, Pill } from '../../components/ui'
import { ACCEPTED, explain } from './help'
import type { UploadItem } from './useUploads'

/** Opens the file picker, optionally for one account. */
export type Pick = (accountId?: string) => void

/**
 * The drop zone and the hidden file input. Dropping anywhere on the page works; the page
 * passes `onFiles`. Returns the picker opener through `children`.
 */
export function Uploader({
  onFiles,
  children,
}: {
  onFiles: (files: File[], accountId?: string) => void
  children: (pick: Pick) => ReactNode
}) {
  const input = useRef<HTMLInputElement>(null)
  const target = useRef<string | undefined>(undefined)
  const [dragging, setDragging] = useState(false)

  useEffect(() => {
    let depth = 0
    const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files')
    const enter = (e: DragEvent) => {
      if (!hasFiles(e)) return
      e.preventDefault()
      depth++
      setDragging(true)
    }
    const over = (e: DragEvent) => hasFiles(e) && e.preventDefault()
    const leave = (e: DragEvent) => {
      if (!hasFiles(e)) return
      depth = Math.max(0, depth - 1)
      if (depth === 0) setDragging(false)
    }
    const drop = (e: DragEvent) => {
      if (!hasFiles(e)) return
      e.preventDefault()
      depth = 0
      setDragging(false)
      const files = [...(e.dataTransfer?.files ?? [])]
      if (files.length) onFiles(files)
    }
    window.addEventListener('dragenter', enter)
    window.addEventListener('dragover', over)
    window.addEventListener('dragleave', leave)
    window.addEventListener('drop', drop)
    return () => {
      window.removeEventListener('dragenter', enter)
      window.removeEventListener('dragover', over)
      window.removeEventListener('dragleave', leave)
      window.removeEventListener('drop', drop)
    }
  }, [onFiles])

  const pick: Pick = (accountId) => {
    target.current = accountId
    input.current?.click()
  }

  return (
    <>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        accept={ACCEPTED.join(',')}
        aria-label="Statement files"
        data-testid="file-input"
        onChange={(e) => {
          const files = [...(e.target.files ?? [])]
          e.target.value = ''
          if (files.length) onFiles(files, target.current)
        }}
      />
      <div
        className={`flex flex-col items-center gap-2 rounded-lg border-2 border-dashed px-6 py-8 text-center ${
          dragging ? 'border-brand bg-brand-soft' : 'border-border-strong bg-surface'
        }`}
      >
        <Icon name="upload" className="size-8 text-brand" />
        <h2 className="font-semibold">Upload a statement</h2>
        <p className="max-w-sm text-sm text-ink-muted">
          PDF, OFX/QFX or CSV, up to 20 MB each. Choose several at once. LedgerLens detects the bank
          and account where it can.
        </p>
        <button type="button" className={`${btnPrimary} mt-1 h-10 px-5`} onClick={() => pick()}>
          Choose files
        </button>
        <p className="hidden text-xs text-ink-muted sm:block">or drop them anywhere on this page</p>
      </div>
      {children(pick)}
    </>
  )
}

const STEPS = ['Received', 'Read and checked', 'Result'] as const

function Steps({ item, imp }: { item: UploadItem; imp?: Import }) {
  const reading = item.state === 'sent' && imp?.status === 'queued'
  const done = item.state === 'sent' && imp && imp.status !== 'queued'
  const at = item.state === 'sending' ? 0 : reading ? 1 : done ? 3 : 1
  return (
    <ol className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-ink-muted" aria-label="Progress">
      {STEPS.map((s, n) => (
        <li
          key={s}
          aria-current={n === at ? 'step' : undefined}
          className={n < at ? 'text-brand' : n === at ? 'font-semibold text-ink' : ''}
        >
          {n < at ? '\u2713 ' : ''}
          {s}
        </li>
      ))}
    </ol>
  )
}

/** What happened to each file uploaded in this visit; follows the import while it is read. */
export function UploadProgress({
  items,
  isAdmin,
  onDismiss,
}: {
  items: UploadItem[]
  isAdmin: boolean
  onDismiss: (key: number) => void
}) {
  // Polls while anything is being read, so rows move on without a reload.
  const list = useImports({ limit: 20 })
  const qc = useQueryClient()
  const queued = (list.data ?? []).filter((i) => i.status === 'queued').length
  const was = useRef(queued)
  useEffect(() => {
    // A file finished being read: the per-account list and ledger figures changed.
    if (queued < was.current) invalidate(qc, K.statements, ...LEDGER)
    was.current = queued
  }, [queued, qc])
  if (!items.length) return null
  const live = new Map((list.data ?? []).map((i) => [i.id, i]))
  return (
    <section aria-label="Uploads in progress" className="flex flex-col gap-2">
      {items.map((item) => {
        const imp = (item.import && live.get(item.import.id)) || item.import
        const e = imp && item.state === 'sent' ? explain(imp, isAdmin) : undefined
        return (
          <div key={item.key} className="rounded-lg border border-border bg-surface p-3">
            <div className="flex items-center gap-2">
              <Icon name="receipt" className="size-4 shrink-0 text-ink-muted" />
              <span className="min-w-0 flex-1 truncate font-mono text-sm">{item.name}</span>
              {e && <Pill tone={e.tone}>{e.label}</Pill>}
              {item.state === 'error' && <Pill tone="bad">Not uploaded</Pill>}
              <button
                type="button"
                aria-label={`Dismiss ${item.name}`}
                className="grid size-7 place-items-center rounded-md hover:bg-surface-2"
                onClick={() => onDismiss(item.key)}
              >
                <Icon name="close" className="size-3.5" />
              </button>
            </div>
            {item.state === 'error' ? (
              <p role="alert" className="mt-2 text-sm text-danger">
                {item.error} Nothing was changed.
              </p>
            ) : (
              <div className="mt-2 flex flex-col gap-1.5" aria-live="polite">
                <Steps item={item} imp={imp} />
                {e && imp && imp.status !== 'queued' && (
                  <>
                    <p className="text-sm">{e.title}.</p>
                    <p className="text-sm text-ink-muted">{e.next}</p>
                    <Link
                      to={`/statements/${imp.id}`}
                      className="text-sm font-medium text-brand underline"
                    >
                      {imp.status === 'committed' ? 'See the details' : 'Open and fix'}
                    </Link>
                  </>
                )}
              </div>
            )}
          </div>
        )
      })}
    </section>
  )
}

export function NoAccountsBanner() {
  return (
    <Banner
      tone="warn"
      title="Add your accounts first"
      action={
        <Link to="/household" className="font-medium text-brand underline">
          Household
        </Link>
      }
    >
      A statement is filed under an account. Add the account, then upload.
    </Banner>
  )
}
