import { useSearchParams } from 'react-router'
import { PageHeader } from '../components/EmptyState'
import { Segmented } from '../components/Segmented'
import { Accounts } from './household/Accounts'
import { Categories } from './household/Categories'
import { People } from './household/People'
import { Places } from './household/Places'
import { Rules } from './household/Rules'

const TABS = ['accounts', 'people', 'categories', 'places', 'rules'] as const
type Tab = (typeof TABS)[number]

const isTab = (v: string | null): v is Tab => TABS.some((t) => t === v)

/** People, accounts, categories and rules. The tab lives in the URL (`?tab=`). */
export function Household() {
  const [params, setParams] = useSearchParams()
  const raw = params.get('tab')
  const tab: Tab = isTab(raw) ? raw : 'accounts'
  return (
    <>
      <PageHeader title="Household">
        Who is in it, where the money sits, and how it is sorted.
      </PageHeader>
      <Segmented<Tab>
        label="Household section"
        className="mb-5 max-w-full overflow-x-auto"
        value={tab}
        onChange={(t) => setParams({ tab: t }, { replace: true })}
        options={[
          { value: 'accounts', label: 'Accounts' },
          { value: 'people', label: 'People' },
          { value: 'categories', label: 'Categories' },
          { value: 'places', label: 'Places' },
          { value: 'rules', label: 'Rules' },
        ]}
      />
      {tab === 'accounts' && <Accounts />}
      {tab === 'people' && <People />}
      {tab === 'categories' && <Categories />}
      {tab === 'places' && <Places />}
      {tab === 'rules' && <Rules />}
    </>
  )
}
