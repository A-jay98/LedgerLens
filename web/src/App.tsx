import { useEffect, useState } from 'react'
import { api } from './api/client'

export function App() {
  const [version, setVersion] = useState<string>()
  useEffect(() => {
    api.GET('/health').then(({ data }) => setVersion(data?.version))
  }, [])
  return (
    <main className="mx-auto max-w-xl p-8">
      <h1 className="text-3xl font-semibold">LedgerLens</h1>
      <p className="mt-2 text-neutral-600">Under construction.</p>
      <p className="mt-4 text-sm text-neutral-500">Server: {version ?? '…'}</p>
    </main>
  )
}
