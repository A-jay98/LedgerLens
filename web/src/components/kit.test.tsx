import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { ids } from '../test/fixtures'
import { mockApi, renderWithProviders } from '../test/mockApi'
import { Amount } from './Amount'
import { CategoryPicker } from './CategoryPicker'
import { CategoryPill } from './CategoryPill'
import { Meter } from './Meter'
import { MonthNav } from './MonthNav'
import { PersonAvatar } from './PersonAvatar'
import { WhoFilter } from './WhoFilter'

afterEach(() => vi.unstubAllGlobals())

it('Amount marks credits with a plus and leaves spending plain', () => {
  renderWithProviders(
    <>
      <Amount cents={-1250} />
      <Amount cents={460000} whole />
    </>,
  )
  expect(screen.getByText('$12.50')).toBeInTheDocument()
  expect(screen.getByText('+$4,600')).toHaveClass('text-positive')
})

it('CategoryPill shows the path, dashed when suggested, and an empty state', async () => {
  mockApi()
  renderWithProviders(
    <>
      <CategoryPill categoryId={ids.dining} suggested />
      <CategoryPill />
    </>,
  )
  const pill = (await screen.findByText('Food › Dining out')).closest('span.inline-flex')
  expect(pill).toHaveClass('border-dashed')
  expect(screen.getByText('Uncategorised')).toBeInTheDocument()
})

it('CategoryPicker picks a child; a parent only opens its children', async () => {
  mockApi()
  const picked: string[] = []
  renderWithProviders(<CategoryPicker kind="spend" onChange={(id) => picked.push(id)} />)
  await userEvent.click(await screen.findByRole('button', { name: /Food/ }))
  expect(picked).toEqual([])
  expect(screen.queryByRole('button', { name: /Money in/ })).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: /Dining out/ }))
  expect(picked).toEqual([ids.dining])
})

it('CategoryPicker with allowGroups can pick a whole parent', async () => {
  mockApi()
  const picked: string[] = []
  renderWithProviders(
    <CategoryPicker kind="spend" allowGroups onChange={(id) => picked.push(id)} />,
  )
  await userEvent.click(await screen.findByRole('button', { name: /^Food/ }))
  await userEvent.click(screen.getByRole('button', { name: 'All Food' }))
  expect(picked).toEqual([ids.food])
})

it('CategoryPicker adds a category in place and picks it', async () => {
  const calls = mockApi({
    'POST /api/categories': Response.json(
      {
        id: ids.rent,
        name: 'Beauty',
        kind: 'spend',
        colorSlot: 1,
        icon: 'dots',
        sort: 0,
        archived: false,
      },
      { status: 201 },
    ),
  })
  const picked: string[] = []
  renderWithProviders(<CategoryPicker kind="spend" onChange={(id) => picked.push(id)} />)
  await userEvent.click(await screen.findByRole('button', { name: '+ New category' }))
  await userEvent.type(screen.getByLabelText('New category'), 'Beauty{Enter}')
  await vi.waitFor(() => expect(picked).toEqual([ids.rent]))
  const body = calls.find((c) => c.method === 'POST')?.body as Record<string, unknown>
  expect(body).toMatchObject({ name: 'Beauty', kind: 'spend' })
  expect(body.parentId).toBeUndefined()
  expect(screen.getByRole('link', { name: 'Manage categories' })).toHaveAttribute(
    'href',
    '/household?tab=categories',
  )
})

it('WhoFilter lists everyone and reports the choice; hidden with one person', async () => {
  mockApi()
  const seen: (string | undefined)[] = []
  const { unmount } = renderWithProviders(<WhoFilter onChange={(p) => seen.push(p)} />)
  await userEvent.click(await screen.findByRole('button', { name: 'Jo Kim' }))
  await userEvent.click(screen.getByRole('button', { name: 'All' }))
  expect(seen).toEqual([ids.personB, undefined])
  unmount()

  mockApi({
    'GET /api/persons': { persons: [{ id: ids.personA, displayName: 'Sam', hasLogin: true }] },
  })
  const { container } = renderWithProviders(<WhoFilter onChange={() => {}} />)
  await new Promise((r) => setTimeout(r, 20))
  expect(container).toBeEmptyDOMElement()
})

it('PersonAvatar uses initials, filled for the first person and half for joint', async () => {
  mockApi()
  renderWithProviders(
    <>
      <PersonAvatar personId={ids.personA} />
      <PersonAvatar personId={ids.personB} />
      <PersonAvatar joint />
    </>,
  )
  expect(await screen.findByRole('img', { name: 'Sam Rivera' })).toHaveTextContent('SR')
  expect(screen.getByRole('img', { name: 'Jo Kim' })).not.toHaveClass('bg-ink')
  expect(screen.getByRole('img', { name: 'Joint' })).toBeInTheDocument()
})

it('MonthNav steps months and stops at its limits', async () => {
  const seen: string[] = []
  renderWithProviders(
    <MonthNav month="2026-11" min="2026-10" max="2026-11" onChange={(m) => seen.push(m)} />,
  )
  expect(screen.getByText('November 2026')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: /Next month/ })).toBeDisabled()
  await userEvent.click(screen.getByRole('button', { name: /Previous month/ }))
  expect(seen).toEqual(['2026-10'])
})

it('Meter exposes its value and hatches when over', () => {
  renderWithProviders(<Meter value={150} max={100} label="Food: over" />)
  const m = screen.getByRole('meter', { name: 'Food: over' })
  expect(m).toHaveAttribute('aria-valuenow', '150')
  expect(m.querySelector('i')?.getAttribute('style')).toContain('repeating-linear-gradient')
})
