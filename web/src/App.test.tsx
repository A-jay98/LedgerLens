import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { AppRoutes } from './App'
import { apiFetch, redirectToLogin } from './api/client'
import { Login } from './routes/Login'

const ME = {
  id: '018f0000-0000-7000-8000-000000000001',
  displayName: 'Alex',
  email: 'a@x',
  isAdmin: false,
  theme: 'system',
  onboarding: 'none',
}

function mount(path: string, me: object | number) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () =>
      typeof me === 'number' ? new Response(null, { status: me }) : Response.json(me),
    ),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => localStorage.clear())
afterEach(() => vi.unstubAllGlobals())

it('mounts no page, so fires no data request, until we know who is signed in', async () => {
  const urls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (req: Request) => {
      urls.push(new URL(req.url).pathname)
      return Response.json({ ...ME, onboarding: 'create_household' })
    }),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/']}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await screen.findByLabelText('Household name')
  expect(urls).toEqual(['/api/me'])
})

it('renders the nav and Home', async () => {
  mount('/', ME)
  expect(await screen.findByRole('heading', { name: 'Home' })).toBeInTheDocument()
  for (const name of ['Home', 'Spending', 'Plan'])
    expect(screen.getAllByRole('link', { name }).length).toBeGreaterThan(0)
  expect(screen.getAllByRole('button', { name: /Add/ }).length).toBeGreaterThan(0)
})

it('keeps old URLs and shows them under their section tabs', async () => {
  mount('/bills', ME)
  expect(await screen.findByRole('navigation', { name: 'Plan' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Goals' })).toBeInTheDocument()
})

it('sends /spending to Flow', async () => {
  mount('/spending', ME)
  expect(await screen.findByRole('navigation', { name: 'Spending' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Trends' })).toBeInTheDocument()
})

it('keeps Statements and Review one level down, under Add', async () => {
  mount('/', ME)
  await userEvent.click((await screen.findAllByRole('button', { name: /^Add$/ }))[0] as HTMLElement)
  expect(await screen.findByRole('link', { name: /^Statement/ })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /^Review/ })).toBeInTheDocument()
})

it.each([
  ['/transactions', 'Transactions'],
  ['/household', 'Household'],
  ['/statements/abc', 'Statement'],
  ['/flow', 'Flow'],
  ['/review', 'Review'],
])('routes %s to its page', async (path, heading) => {
  mount(path, ME)
  expect(await screen.findByRole('heading', { name: heading })).toBeInTheDocument()
})

it('lists the new admin tabs and routes to them', async () => {
  mount('/admin/llm', { ...ME, isAdmin: true })
  expect(await screen.findByRole('heading', { name: 'LLM' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Telemetry' })).toBeInTheDocument()
})

it('hides Admin from non-admins and blocks /admin', async () => {
  mount('/admin', { ...ME, displayName: 'P', email: 'p@x' })
  expect(await screen.findByText('Admins only')).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()
})

it('lets admins into /admin', async () => {
  mount('/admin/logs', { ...ME, isAdmin: true })
  expect(await screen.findByRole('navigation', { name: 'Admin' })).toBeInTheDocument()
})

it('shows the admin area to an admin who has no household yet', async () => {
  mount('/admin/logs', { ...ME, isAdmin: true, onboarding: 'create_household' })
  expect(await screen.findByRole('navigation', { name: 'Admin' })).toBeInTheDocument()
})

it('switches theme and remembers it', async () => {
  mount('/profile', ME)
  await userEvent.click(await screen.findByRole('button', { name: 'Dark' }))
  expect(document.documentElement.dataset.theme).toBe('dark')
  expect(localStorage.getItem('ll-theme')).toBe('dark')
})

it('cycles the theme from the nav toggle', async () => {
  mount('/', ME)
  await userEvent.click(
    (await screen.findAllByRole('button', { name: 'Settings' }))[0] as HTMLElement,
  )
  await userEvent.click(await screen.findByRole('button', { name: /^Theme: System/ }))
  expect(localStorage.getItem('ll-theme')).toBe('light')
  await userEvent.click(await screen.findByRole('button', { name: /^Theme: Light/ }))
  expect(document.documentElement.dataset.theme).toBe('dark')
})

it('sends 401s to /login with the return path', () => {
  const assign = vi.fn()
  vi.stubGlobal('location', { pathname: '/bills', search: '?m=1', assign })
  redirectToLogin()
  expect(assign).toHaveBeenCalledWith('/login?next=%2Fbills%3Fm%3D1')
})

it('only forwards same-origin next paths to sign-in', () => {
  for (const bad of ['//evil.com', '/\\evil.com', '/login']) {
    window.history.pushState({}, '', `/login?next=${encodeURIComponent(bad)}`)
    const { container, unmount } = render(<Login />)
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/api/auth/login?next=%2F')
    unmount()
  }
})

it('shows why sign-in failed', () => {
  window.history.pushState({}, '', '/login?error=not_authorized')
  render(<Login />)
  expect(screen.getByRole('alert')).toHaveTextContent('not in a LedgerLens group')
})

it('asks an admin with a stale check to re-confirm, not to sign in again', async () => {
  const assign = vi.fn()
  vi.stubGlobal('location', { pathname: '/admin', search: '', assign })
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => Response.json({ code: 'reauth_required', status: 401 }, { status: 401 })),
  )
  await apiFetch(new Request('http://localhost/api/admin/users'))
  expect(assign).toHaveBeenCalledWith('/api/auth/login?next=%2Fadmin')
})

it('walks the first admin through creating the household', async () => {
  const fetchMock = vi.fn(async (req: Request) =>
    req.method === 'POST'
      ? Response.json({ id: 'h', name: 'Home', members: [] }, { status: 201 })
      : Response.json({ ...ME, isAdmin: true, onboarding: 'create_household' }),
  )
  vi.stubGlobal('fetch', fetchMock)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/']}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await userEvent.type(await screen.findByLabelText('Household name'), 'Home')
  await userEvent.click(screen.getByRole('button', { name: 'Create household' }))
  const post = fetchMock.mock.calls.map(([r]) => r).find((r) => r.method === 'POST')
  expect(post?.url).toMatch(/\/api\/household$/)
  expect(await post?.clone().json()).toEqual({ name: 'Home' })
})

it('tells a user who is not in a household yet to wait', async () => {
  mount('/', { ...ME, onboarding: 'awaiting_admin' })
  expect(await screen.findByText('Waiting for an admin')).toBeInTheDocument()
})
