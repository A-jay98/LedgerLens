import { type FormEvent, useId, useState } from 'react'
import { Link } from 'react-router'
import {
  type DeviceToken,
  isMcpToken,
  useCreateMcpToken,
  useDeviceTokens,
  useMcpStatus,
  useRevokeDeviceToken,
} from '../../api/hooks/deviceTokens'
import { Icon } from '../../components/Icon'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, input, Loading } from '../../components/ui'
import { useMe } from '../../session'

const endpoint = () => `${window.location.origin}/api/mcp`
const TOKEN_FILE = '~/.config/ledgerlens/token'

const sentence = (iso: string) =>
  new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })

/** "Connect Claude": lets Claude Desktop or Claude Code on a laptop read spending and propose order matches. */
export function ConnectClaude() {
  const status = useMcpStatus()
  const me = useMe()
  const all = useDeviceTokens()
  const revoke = useRevokeDeviceToken()
  const [open, setOpen] = useState(false)
  const [confirming, setConfirming] = useState<string | null>(null)
  const tokens = all.data?.filter(isMcpToken)
  const enabled = status.data?.enabled === true
  return (
    <section aria-labelledby="claude-h" className="mb-6 rounded-lg border border-border bg-surface">
      <div className="flex items-start gap-3 px-4 pb-2 pt-4">
        <div className="min-w-0 flex-1">
          <h2 id="claude-h" className="text-[17px] font-semibold">
            Connect Claude
          </h2>
          <p className="text-sm text-ink-muted">
            Ask Claude Desktop or Claude Code on your computer about your spending, and have it
            match online orders from your email to card charges. It acts as you, never as an admin.
            Claude can only propose order matches; you confirm them under Orders.
          </p>
        </div>
        {enabled && (
          <button type="button" className={`${btnPrimary} shrink-0`} onClick={() => setOpen(true)}>
            Connect a computer
          </button>
        )}
      </div>
      <div className="pb-2">
        <Loading query={status} />
        {status.data && !enabled && (
          <p className="px-4 pb-2 text-sm text-ink-muted">
            This is switched off.{' '}
            {me.data?.isAdmin ? (
              <>
                Turn on <code className="font-mono text-xs">flag.mcp</code> in{' '}
                <Link to="/admin/settings" className="underline">
                  Admin → Settings
                </Link>
                .
              </>
            ) : (
              'An admin can turn it on in Admin → Settings.'
            )}
          </p>
        )}
        {enabled && tokens?.length === 0 && (
          <p className="px-4 pb-2 text-sm text-ink-muted">No computers connected yet.</p>
        )}
        {enabled && tokens?.length ? (
          <ul className="divide-y divide-border border-t border-border">
            {tokens.map((t: DeviceToken) => (
              <li key={t.id} className="flex items-center gap-3 px-4 py-3">
                <Icon name="upload" className="size-4 shrink-0 text-ink-muted" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{t.name}</span>
                  <span className="block text-xs text-ink-muted">
                    {t.scopes.includes('mcp:write') ? 'Read and propose' : 'Read only'}
                    {' \u00b7 '}
                    added {sentence(t.createdAt)}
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
      <Sheet open={open} onClose={() => setOpen(false)} title="Connect Claude to LedgerLens">
        <Steps onDone={() => setOpen(false)} />
      </Sheet>
    </section>
  )
}

function Code({ children }: { children: string }) {
  return (
    <pre className="mt-2 overflow-x-auto rounded-sm bg-surface-2 p-2 font-mono text-xs">
      {children}
    </pre>
  )
}

function Steps({ onDone }: { onDone: () => void }) {
  const nameId = useId()
  const [name, setName] = useState('')
  const [write, setWrite] = useState(true)
  const [copied, setCopied] = useState(false)
  const create = useCreateMcpToken()
  const secret = create.data?.secret

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (name.trim()) create.mutate({ name: name.trim(), write })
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
  const desktopConfig = JSON.stringify(
    {
      mcpServers: {
        ledgerlens: {
          command: 'ledgerlens',
          args: ['mcp', '--url', endpoint(), '--token-file', '/Users/YOU/.config/ledgerlens/token'],
        },
      },
    },
    null,
    2,
  )

  return (
    <div className="flex flex-col gap-5">
      <ol className="flex flex-col gap-5 text-sm">
        <li>
          <p className="font-medium">1. Name the computer and choose what Claude may do</p>
          <form onSubmit={submit} className="mt-2 flex flex-col gap-2">
            <div className="flex gap-2">
              <label htmlFor={nameId} className="sr-only">
                Computer name
              </label>
              <input
                id={nameId}
                className={`${input} min-w-0 flex-1 disabled:bg-surface-2 disabled:text-ink-muted`}
                value={name}
                maxLength={80}
                placeholder="e.g. Laptop"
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
            </div>
            <label className="flex items-start gap-2">
              <input
                type="checkbox"
                className="mt-1"
                checked={write}
                disabled={!!secret}
                onChange={(e) => setWrite(e.target.checked)}
              />
              <span>
                Let Claude categorise transactions, make rules and propose order matches
                <span className="block text-ink-muted">
                  Untick for read only. Every change is recorded in the audit trail.
                </span>
              </span>
            </label>
          </form>
          <ErrorLine error={create.error} />
        </li>
        <li>
          <p className="font-medium">2. Copy the token</p>
          {secret ? (
            <>
              <p className="text-ink-muted">
                Shown once. Anyone with it can read your household&apos;s spending: keep it in a
                file only you can read, and revoke it here if the computer is lost.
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
          <p className="font-medium">3. On your computer: install the bridge and save the token</p>
          <p className="text-ink-muted">
            Claude Desktop and Claude Code talk to LedgerLens through the small{' '}
            <code className="font-mono text-xs">ledgerlens</code> program, which adds your token.
            Get the build for your computer from the{' '}
            <a
              className="underline"
              href="https://github.com/A-jay98/LedgerLens/releases/latest"
              target="_blank"
              rel="noreferrer"
            >
              latest release
            </a>{' '}
            and put it on your PATH. On a Mac, with the token copied:
          </p>
          <Code>{`chmod +x ledgerlens-darwin-arm64
sudo mv ledgerlens-darwin-arm64 /usr/local/bin/ledgerlens
mkdir -p ~/.config/ledgerlens && umask 077
pbpaste > ${TOKEN_FILE}`}</Code>
        </li>
        <li>
          <p className="font-medium">4a. Claude Desktop</p>
          <p className="text-ink-muted">
            Settings → Developer → Edit Config. Add this under{' '}
            <code className="font-mono text-xs">mcpServers</code> (use your own user name in the
            path), save, then quit and reopen Claude Desktop.
          </p>
          <Code>{desktopConfig}</Code>
        </li>
        <li>
          <p className="font-medium">4b. Claude Code</p>
          <Code>{`claude mcp add ledgerlens -- ledgerlens mcp --url ${endpoint()} --token-file ${TOKEN_FILE}`}</Code>
        </li>
        <li>
          <p className="font-medium">5. Try it</p>
          <p className="text-ink-muted">
            Ask: &ldquo;How did we do last month?&rdquo; or &ldquo;Which of my uncategorised
            transactions can you sort?&rdquo; For orders, connect Claude&apos;s Gmail connector,
            then ask: &ldquo;Find my Amazon order emails and match them to my card charges.&rdquo;
            Matches show up under Orders for you to confirm.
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
