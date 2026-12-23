import { type FormEvent, useId, useState } from 'react'
import {
  type DeviceToken,
  isMcpToken,
  useCreateDeviceToken,
  useDeviceTokens,
  useRevokeDeviceToken,
} from '../../api/hooks/deviceTokens'
import { Icon } from '../../components/Icon'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input, Loading } from '../../components/ui'

const uploadUrl = () => `${window.location.origin}/api/uploads`

const sentence = (iso: string) =>
  new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })

/** "Upload from your phone": the phones that may upload, and how to add one. */
export function PhoneSetup() {
  const all = useDeviceTokens()
  const tokens = { ...all, data: all.data?.filter((t) => !isMcpToken(t)) }
  const revoke = useRevokeDeviceToken()
  const [open, setOpen] = useState(false)
  const [confirming, setConfirming] = useState<string | null>(null)
  return (
    <section aria-labelledby="phone-h" className="rounded-lg border border-border bg-surface">
      <div className="flex items-start gap-3 px-4 pb-2 pt-4">
        <div className="min-w-0 flex-1">
          <h2 id="phone-h" className="font-serif text-xl font-semibold">
            Upload from your phone
          </h2>
          <p className="text-sm text-ink-muted">
            Share a statement PDF from Files or Mail to LedgerLens with an iPhone Shortcut. Each
            phone has its own token that can only upload statements.
          </p>
        </div>
        <button type="button" className={`${btnPrimary} shrink-0`} onClick={() => setOpen(true)}>
          Set up a phone
        </button>
      </div>
      <div className="pb-2">
        <Loading query={tokens} />
        {tokens.data?.length === 0 && (
          <p className="px-4 pb-2 text-sm text-ink-muted">No phones set up yet.</p>
        )}
        {tokens.data?.length ? (
          <ul className="divide-y divide-border border-t border-border">
            {tokens.data.map((t: DeviceToken) => (
              <li key={t.id} className="flex items-center gap-3 px-4 py-3">
                <Icon name="upload" className="size-4 shrink-0 text-ink-muted" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{t.name}</span>
                  <span className="block text-xs text-ink-muted">
                    Added {sentence(t.createdAt)}
                    {' \u00b7 '}
                    {t.lastUsedAt ? `last used ${sentence(t.lastUsedAt)}` : 'never used'}
                  </span>
                </span>
                {confirming === t.id ? (
                  <span className="flex gap-2">
                    <button
                      type="button"
                      className={`${btn} text-danger`}
                      disabled={revoke.isPending}
                      onClick={() => revoke.mutate(t.id, { onSettled: () => setConfirming(null) })}
                    >
                      Revoke {t.name}
                    </button>
                    <button type="button" className={btn} onClick={() => setConfirming(null)}>
                      Keep
                    </button>
                  </span>
                ) : (
                  <button
                    type="button"
                    className={btn}
                    aria-label={`Revoke ${t.name}`}
                    onClick={() => setConfirming(t.id)}
                  >
                    Revoke
                  </button>
                )}
              </li>
            ))}
          </ul>
        ) : null}
        {revoke.error && (
          <div className="px-4 pb-2">
            <ErrorLine error={revoke.error} />
          </div>
        )}
      </div>
      <Sheet open={open} onClose={() => setOpen(false)} title="Set up iPhone upload">
        <SetupSteps onDone={() => setOpen(false)} />
      </Sheet>
    </section>
  )
}

function SetupSteps({ onDone }: { onDone: () => void }) {
  const nameId = useId()
  const [name, setName] = useState('')
  const [copied, setCopied] = useState(false)
  const create = useCreateDeviceToken()
  const secret = create.data?.secret

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (name.trim()) create.mutate(name.trim())
  }
  const copy = async () => {
    if (!secret) return
    try {
      await navigator.clipboard.writeText(secret)
      setCopied(true)
    } catch {
      setCopied(false) // the token stays selectable below
    }
  }

  return (
    <div className="flex flex-col gap-5">
      <ol className="flex flex-col gap-5 text-sm">
        <li>
          <p className="font-medium">1. Name the phone</p>
          <p className="text-ink-muted">
            Each phone gets its own token, so you can revoke one without the other.
          </p>
          <form onSubmit={submit} className="mt-2 flex gap-2">
            <label htmlFor={nameId} className="sr-only">
              Phone name
            </label>
            <input
              id={nameId}
              className={`${input} min-w-0 flex-1 disabled:bg-surface-2 disabled:text-ink-muted`}
              value={name}
              maxLength={80}
              placeholder="e.g. Partner's iPhone"
              disabled={!!secret}
              onChange={(e) => setName(e.target.value)}
            />
            <button
              type="submit"
              className={btnPrimary}
              disabled={!!secret || create.isPending || !name.trim()}
            >
              Create token
            </button>
          </form>
          <ErrorLine error={create.error} />
        </li>
        <li>
          <p className="font-medium">2. Copy the token</p>
          {secret ? (
            <>
              <p className="text-ink-muted">
                Shown once. It can only upload statements; it can&apos;t read anything.
              </p>
              <div className="mt-2 flex items-center gap-2">
                <code
                  data-testid="token-secret"
                  className="min-w-0 flex-1 break-all rounded-sm bg-surface-2 px-2 py-1.5 font-mono text-xs"
                >
                  {secret}
                </code>
                <button type="button" className={btn} onClick={copy}>
                  {copied ? 'Copied' : 'Copy'}
                </button>
              </div>
            </>
          ) : (
            <p className="text-ink-muted">Appears here after you create it.</p>
          )}
        </li>
        <li>
          <p className="font-medium">3. Build the Shortcut on the phone</p>
          <p className="text-ink-muted">
            In the Shortcuts app, tap + and add these actions in order. These steps follow
            Apple&apos;s documented actions and have not been tried on a phone yet.
          </p>
          <ol className="mt-2 list-decimal space-y-2 pl-5">
            <li>
              Open the shortcut&apos;s settings and turn on <b>Show in Share Sheet</b>. Accept{' '}
              <b>PDFs</b> and <b>Files</b>: this is the <b>Receive Files from Share Sheet</b> step.
            </li>
            <li>
              Add <b>Get Contents of URL</b>. URL:{' '}
              <code className="break-all font-mono text-xs">{uploadUrl()}</code>
            </li>
            <li>
              Tap <b>Show More</b>. Method: <b>POST</b>.
            </li>
            <li>
              Add header <code className="font-mono text-xs">Authorization</code> with the value{' '}
              <code className="font-mono text-xs">Bearer</code>, a space, then the token.
            </li>
            <li>
              Add header <code className="font-mono text-xs">Content-Type</code> with the value{' '}
              <code className="font-mono text-xs">application/octet-stream</code>.
            </li>
            <li>
              Request Body: <b>File</b>, and choose <b>Shortcut Input</b>.
            </li>
            <li>
              Add <b>Get Dictionary Value</b> for the key{' '}
              <code className="font-mono text-xs">status</code> from <b>Contents of URL</b>, then{' '}
              <b>Show Notification</b> with that value.
            </li>
          </ol>
        </li>
        <li>
          <p className="font-medium">4. Try it</p>
          <p className="text-ink-muted">
            In Files or Mail, tap Share on a statement PDF, then the shortcut. The notification
            shows how the import went; the file also appears under Recent uploads.
          </p>
        </li>
      </ol>
      <div className="flex justify-end">
        <button type="button" className={secret ? btnPrimary : btn} onClick={onDone}>
          {secret ? 'Done' : 'Close'}
        </button>
      </div>
    </div>
  )
}
