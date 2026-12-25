import { useUpdateMe } from '../session'
import { type ThemePref, useTheme } from '../theme'
import { Icon, type IconName } from './Icon'

const ORDER: ThemePref[] = ['light', 'dark', 'system']
const META: Record<ThemePref, { label: string; icon: IconName }> = {
  light: { label: 'Light', icon: 'sun' },
  dark: { label: 'Dark', icon: 'moon' },
  system: { label: 'System', icon: 'monitor' },
}

/** One-tap cycle Light → Dark → System. Per-browser; also saved to the profile when signed in. */
export function ThemeToggle({ withLabel = false }: { withLabel?: boolean }) {
  const { pref, setPref } = useTheme()
  const update = useUpdateMe()
  const next = ORDER[(ORDER.indexOf(pref) + 1) % ORDER.length] ?? 'system'
  return (
    <button
      type="button"
      onClick={() => {
        setPref(next)
        update.mutate({ theme: next })
      }}
      aria-label={`Theme: ${META[pref].label}. Switch to ${META[next].label}`}
      title={`Theme: ${META[pref].label}`}
      className={
        withLabel
          ? 'flex h-11 w-full items-center gap-3 rounded-md px-3 font-medium text-ink-muted hover:bg-surface-2 hover:text-ink'
          : 'grid size-10 place-items-center rounded-md text-ink-muted hover:bg-surface-2'
      }
    >
      <Icon name={META[pref].icon} />
      {withLabel && `Theme: ${META[pref].label}`}
    </button>
  )
}
