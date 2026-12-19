import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { AppRoutes } from './App'
import { redirectToLogin } from './api/client'
import { Login } from './routes/Login'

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

it('renders the nav and an empty Home', async () => {
  mount('/', { displayName: 'AJ', email: 'a@x', isAdmin: false })
  expect(screen.getAllByRole('link', { name: 'Flow' }).length).toBeGreaterThan(0)
  expect(screen.getByRole('heading', { name: 'Home' })).toBeInTheDocument()
  expect(screen.getByText('Nothing here yet')).toBeInTheDocument()
})

it('hides Admin from non-admins and blocks /admin', async () => {
  mount('/admin', { displayName: 'P', email: 'p@x', isAdmin: false })
  expect(await screen.findByText('Admins only')).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()
})

it('lets admins into /admin', async () => {
  mount('/admin', { displayName: 'AJ', email: 'a@x', isAdmin: true })
  expect(await screen.findByText('Nothing to administer yet')).toBeInTheDocument()
  expect(screen.getAllByRole('link', { name: 'Admin' }).length).toBeGreaterThan(0)
})

it('switches theme and remembers it', async () => {
  mount('/profile', { displayName: 'AJ', email: 'a@x', isAdmin: false })
  await userEvent.click(screen.getByRole('button', { name: 'Dark' }))
  expect(document.documentElement.dataset.theme).toBe('dark')
  expect(localStorage.getItem('ll-theme')).toBe('dark')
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
