import { useAccounts } from '../api/hooks/accounts'
import { PageHeader } from '../components/EmptyState'
import { useMe } from '../session'
import { AccountStatus } from './statements/AccountStatus'
import { PhoneSetup } from './statements/PhoneSetup'
import { RecentUploads } from './statements/RecentUploads'
import { NoAccountsBanner, Uploader, UploadProgress } from './statements/Uploader'
import { useUploads } from './statements/useUploads'

export function Statements() {
  const me = useMe()
  const accounts = useAccounts()
  const { items, send, dismiss } = useUploads()
  const isAdmin = !!me.data?.isAdmin
  return (
    <>
      <PageHeader title="Statements">
        Upload each account&apos;s statement. Every one is checked to the cent before anything is
        imported.
      </PageHeader>
      <div className="grid gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-4">
          {accounts.data?.length === 0 && <NoAccountsBanner />}
          <Uploader onFiles={send}>
            {(pick) => (
              <>
                <UploadProgress items={items} isAdmin={isAdmin} onDismiss={dismiss} />
                <AccountStatus pick={pick} />
              </>
            )}
          </Uploader>
        </div>
        <div className="flex flex-col gap-4">
          <PhoneSetup />
          <RecentUploads isAdmin={isAdmin} />
        </div>
      </div>
    </>
  )
}
