import { useState } from 'react'
import { PageHeader } from '../../components/EmptyState'
import { btn, card, ErrorLine, input, Loading, Pill } from '../../components/ui'
import { when } from '../../lib/format'
import { type Setting, useResetSetting, useSetSetting, useSettings } from './api'

/** The value as text for the editor; JSON settings are pretty-printed. */
function toText(s: Setting): string {
  if (s.secret) return ''
  const v = s.value
  if (s.kind === 'json') return JSON.stringify(v, null, 2)
  return v === undefined || v === null ? '' : String(v)
}

/** Parses editor text into the JSON value the server expects. */
function fromText(s: Setting, text: string): unknown {
  switch (s.kind) {
    case 'int':
      return Number(text)
    case 'json':
      return JSON.parse(text)
    default:
      return text
  }
}

function Editor({ s }: { s: Setting }) {
  const set = useSetSetting()
  const reset = useResetSetting()
  const [draft, setDraft] = useState<string | null>(null)
  const [parseError, setParseError] = useState<string | null>(null)
  const text = draft ?? toText(s)
  const dirty = draft !== null && draft !== toText(s)

  const save = (value: unknown) =>
    set.mutate({ key: s.key, value }, { onSuccess: () => setDraft(null) })
  const submit = () => {
    try {
      setParseError(null)
      save(fromText(s, text))
    } catch {
      setParseError('Not valid JSON')
    }
  }

  let field: React.ReactNode
  if (s.kind === 'bool') {
    field = (
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={s.value === true}
          disabled={set.isPending}
          onChange={(e) => save(e.target.checked)}
        />
        {s.value === true ? 'On' : 'Off'}
      </label>
    )
  } else if (s.options && s.options.length > 0) {
    field = (
      <select
        aria-label={s.key}
        value={String(s.value ?? '')}
        disabled={set.isPending}
        onChange={(e) => save(s.kind === 'int' ? Number(e.target.value) : e.target.value)}
        className={input}
      >
        {s.options.map((o) => (
          <option key={String(o)} value={String(o)}>
            {String(o)}
          </option>
        ))}
      </select>
    )
  } else if (s.kind === 'json') {
    field = (
      <textarea
        aria-label={s.key}
        rows={6}
        value={text}
        onChange={(e) => setDraft(e.target.value)}
        className="w-full rounded-md border border-border-strong bg-bg p-2 font-mono text-xs"
      />
    )
  } else {
    field = (
      <input
        aria-label={s.key}
        type={s.secret ? 'password' : s.kind === 'int' ? 'number' : 'text'}
        autoComplete="off"
        placeholder={s.secret ? (s.isSet ? 'Set. Type to replace.' : 'Not set') : undefined}
        value={text}
        onChange={(e) => setDraft(e.target.value)}
        className={`${input} w-full max-w-md`}
      />
    )
  }

  const inline = s.kind === 'string' || s.kind === 'int' || s.kind === 'json'
  return (
    <div className="border-t border-border py-3 first:border-t-0">
      <div className="flex flex-wrap items-center gap-2">
        <code className="text-sm font-medium">{s.key}</code>
        {s.isSet ? <Pill tone="ok">changed</Pill> : <Pill>default</Pill>}
        {s.secret && <Pill tone="warn">secret</Pill>}
      </div>
      <p className="mb-2 text-sm text-ink-muted">{s.description}</p>
      <div className="flex flex-wrap items-start gap-2">
        {field}
        {inline && (
          <button type="button" className={btn} disabled={!dirty || set.isPending} onClick={submit}>
            Save
          </button>
        )}
        {s.isSet && (
          <button
            type="button"
            className={btn}
            disabled={reset.isPending}
            onClick={() => reset.mutate(s.key, { onSuccess: () => setDraft(null) })}
          >
            Restore default
          </button>
        )}
      </div>
      {s.isSet && s.updatedAt && (
        <p className="mt-1 text-xs text-ink-muted">Changed {when(s.updatedAt)}</p>
      )}
      {parseError && (
        <p role="alert" className="text-sm text-danger">
          {parseError}
        </p>
      )}
      <ErrorLine error={set.error ?? reset.error} />
    </div>
  )
}

const TITLES: Record<string, string> = {
  flag: 'Feature flags',
  log: 'Logging',
  retention: 'Retention',
  auth: 'Sign-in',
}

export function Settings() {
  const q = useSettings()
  const groups = new Map<string, Setting[]>()
  for (const s of q.data ?? []) {
    const g = s.key.split('.')[0] ?? s.key
    groups.set(g, [...(groups.get(g) ?? []), s])
  }
  const order = [...groups.keys()].sort((a, b) =>
    a === 'flag' ? -1 : b === 'flag' ? 1 : a.localeCompare(b),
  )
  return (
    <>
      <PageHeader title="Settings">
        Runtime configuration and feature flags. Changes apply immediately and are audited.
      </PageHeader>
      <Loading query={q} />
      <div className="flex flex-col gap-4">
        {order.map((g) => (
          <section key={g} className={card}>
            <h2 className="mb-1 text-[17px] font-semibold">{TITLES[g] ?? g}</h2>
            {groups.get(g)?.map((s) => (
              <Editor key={s.key} s={s} />
            ))}
          </section>
        ))}
      </div>
    </>
  )
}
