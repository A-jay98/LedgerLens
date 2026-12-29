import { Link } from 'react-router'
import { useStory } from '../../api/hooks/story'
import { Icon } from '../../components/Icon'
import { monthName } from '../../lib/dates'

/**
 * "Your December is ready": shown while the latest complete month's story is unplayed.
 * Mount it anywhere (Home, Goals); it renders nothing otherwise.
 */
export function StoryCard() {
  const { data: st } = useStory()
  if (!st || st.status !== 'ready') return null
  const name = monthName(st.month, 'long')
  const waiting = st.others.filter((o) => o.guessed).length
  return (
    <Link
      to={`/story/${st.month}`}
      className="flex items-center gap-4 rounded-lg bg-brand p-5 text-on-brand no-underline"
    >
      <Icon name="spark" className="size-8 shrink-0" />
      <span className="min-w-0 flex-1">
        <b className="block font-serif text-[22px] leading-tight">Your {name} is ready</b>
        <span className="text-sm opacity-90">
          {waiting > 0
            ? 'Your partner has already guessed. Guess yours, then see who was closer.'
            : 'Take a guess, see how it went, pick a dare.'}
        </span>
      </span>
      <Icon name="up" className="size-5 rotate-90" />
    </Link>
  )
}
