import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { StoryPage } from './StoryPage'

afterEach(() => vi.unstubAllGlobals())

const base = {
  month: '2026-11',
  status: 'ready',
  missingAccountIds: [],
  inFocusPct: 100,
  approximate: false,
  me: { personId: 'a', displayName: 'Ana', guessed: false, finished: false },
  others: [{ personId: 'b', displayName: 'Ben', guessed: true, finished: false }],
  verdict: 'pending',
  offers: [],
  newBadges: [],
}

it('asks for a guess first and does not show the partner or the actual', async () => {
  let played = false
  const after = {
    ...base,
    me: { ...base.me, guessed: true, guessCents: 85000, offCents: 5000 },
    others: [{ ...base.others[0], guessCents: 79000, offCents: 1000 }],
    actualCents: 80000,
    verdict: 'decided',
    winnerPersonId: 'b',
  }
  const calls = mockApi({
    'GET /api/story': () => (played ? after : base),
    'PUT /api/story/:month/guess': () => {
      played = true
      return after
    },
  })
  renderWithProviders(<StoryPage />, { path: '/story' })
  expect(await screen.findByText('How much did November cost?')).toBeInTheDocument()
  expect(screen.queryByText('$790')).toBeNull()
  await userEvent.type(screen.getByLabelText('Your guess in dollars'), '850')
  await userEvent.click(screen.getByRole('button', { name: 'Lock it in' }))
  expect(await screen.findByText('Ben was closer')).toBeInTheDocument()
  expect(screen.getByText('$790')).toBeInTheDocument()
  expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ guessCents: 85000 })
})

it('says why a month without statements has no story', async () => {
  mockApi({ 'GET /api/story': { ...base, status: 'not_ready', missingAccountIds: ['x'] } })
  renderWithProviders(<StoryPage />, { path: '/story' })
  expect(await screen.findByText('November is not finished yet')).toBeInTheDocument()
  expect(screen.getByText(/nothing is guessed from half a month/)).toBeInTheDocument()
})
