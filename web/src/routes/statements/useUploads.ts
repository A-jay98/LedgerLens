import { useCallback, useState } from 'react'
import { type Import, useUploadStatement } from '../../api/hooks/imports'
import { fileProblem } from './help'

export type UploadItem = {
  key: number
  name: string
  state: 'sending' | 'sent' | 'error'
  error?: string
  import?: Import
}

let seq = 0

/** Sends files one after another and remembers what happened to each in this visit. */
export function useUploads() {
  const upload = useUploadStatement()
  const [items, setItems] = useState<UploadItem[]>([])

  const send = useCallback(
    async (files: File[], accountId?: string) => {
      const patch = (key: number, p: Partial<UploadItem>) =>
        setItems((cur) => cur.map((i) => (i.key === key ? { ...i, ...p } : i)))
      const fresh: UploadItem[] = files.map((f) => {
        const problem = fileProblem(f)
        return {
          key: ++seq,
          name: f.name,
          state: problem ? 'error' : 'sending',
          error: problem,
        }
      })
      setItems((cur) => [...fresh, ...cur])
      for (const [n, f] of files.entries()) {
        const item = fresh[n] as UploadItem
        if (item.state === 'error') continue
        try {
          const imp = await upload.mutateAsync({ file: f, accountId })
          patch(item.key, { state: 'sent', import: imp })
        } catch (e) {
          patch(item.key, {
            state: 'error',
            error: e instanceof Error ? e.message : 'The upload failed. Try again.',
          })
        }
      }
    },
    [upload.mutateAsync],
  )

  return { items, send, dismiss: (key: number) => setItems((c) => c.filter((i) => i.key !== key)) }
}
