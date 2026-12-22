import { usePersons } from '../api/hooks/household'
import { PersonAvatar } from './PersonAvatar'
import { Segmented } from './Segmented'

/** "All" plus each person. `value` is a person id, or undefined for everyone. Hidden with one person. */
export function WhoFilter({
  value,
  onChange,
}: {
  value?: string
  onChange: (personId?: string) => void
}) {
  const { data } = usePersons()
  if (!data || data.length < 2) return null
  const ALL = '__all'
  return (
    <Segmented
      label="Whose money"
      value={data.some((p) => p.id === value) ? (value as string) : ALL}
      onChange={(v) => onChange(v === ALL ? undefined : v)}
      options={[
        { value: ALL, label: 'All' },
        ...data.map((p) => ({
          value: p.id,
          ariaLabel: p.displayName,
          label: (
            <>
              <PersonAvatar personId={p.id} className="size-5" />
              <span className="max-[420px]:hidden">{p.displayName}</span>
            </>
          ),
        })),
      ]}
    />
  )
}
