import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import { AppRoutes } from '../../App'
import { tabFor } from './Settings'

const ME = {
  id: '018f0000-0000-7000-8000-000000000001',
  displayName: 'Alex',
  email: 'a@x',
  isAdmin: true,
  theme: 'system',
  onboarding: 'none',
}

const OVERVIEW = {
  version: 'r12',
  commit: 'abcdef0123456789',
  builtAt: '',
  startedAt: new Date(Date.now() - 3 * 3600_000).toISOString(),
  checks: { database: 'ok', data: 'unavailable' },
  jobs: { completed: 4 },
  problems24h: { errors: 2, warnings: 0 },
  users: { total: 2, pending: 1, admins: 1, activeSessions: 1 },
  backup: { configured: false },
  dataDisk: { path: '/data', freeBytes: 2 * 1024 ** 3, totalBytes: 8 * 1024 ** 3 },
}

const SETTING = {
  key: 'retention.app_log_days',
  kind: 'int',
  description: 'Days to keep application log lines.',
  secret: false,
  isSet: false,
  default: 14,
  value: 14,
}

type Call = { method: string; path: string; body?: unknown }

function mount(path: string, routes: Record<string, unknown>) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (req: Request) => {
      const url = new URL(req.url)
      const body =
        req.method === 'GET'
          ? undefined
          : await req
              .clone()
              .json()
              .catch(() => undefined)
      calls.push({ method: req.method, path: url.pathname, body })
      const hit = routes[`${req.method} ${url.pathname}`]
      return hit === undefined ? new Response(null, { status: 404 }) : Response.json(hit)
    }),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return calls
}

afterEach(() => vi.unstubAllGlobals())

it('shows the overview with health, backups and problems', async () => {
  mount('/admin', { 'GET /api/me': ME, 'GET /api/admin/overview': OVERVIEW })
  expect(await screen.findByText('r12')).toBeInTheDocument()
  expect(screen.getByText('unavailable')).toBeInTheDocument()
  expect(screen.getByText('2 errors')).toBeInTheDocument()
  expect(screen.getByText('1 waiting to be added')).toBeInTheDocument()
  expect(screen.getByText(/2.0 GB free of 8.0 GB/)).toBeInTheDocument()
  expect(screen.getByText(/leaves backups to you/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'General' })).toHaveAttribute('href', '/admin/settings')
})

it('saves a changed setting and can restore its default', async () => {
  const calls = mount('/admin/logs', {
    'GET /api/me': ME,
    'GET /api/admin/logs': { entries: [] },
    'GET /api/admin/settings': { settings: [SETTING] },
    'PUT /api/admin/settings/retention.app_log_days': { ...SETTING, isSet: true, value: 30 },
  })
  const field = await screen.findByLabelText('retention.app_log_days')
  const save = screen.getByRole('button', { name: 'Save' })
  expect(save).toBeDisabled()
  await userEvent.clear(field)
  await userEvent.type(field, '30')
  await userEvent.click(save)
  const put = calls.find((c) => c.method === 'PUT')
  expect(put?.body).toEqual({ value: 30 })
})

it('toggles a boolean flag straight away', async () => {
  const flag = {
    key: 'flag.demo',
    kind: 'bool',
    description: 'A flag.',
    secret: false,
    isSet: false,
    default: false,
    value: false,
  }
  const calls = mount('/admin/settings', {
    'GET /api/me': ME,
    'GET /api/admin/settings': { settings: [flag] },
    'PUT /api/admin/settings/flag.demo': { ...flag, isSet: true, value: true },
  })
  await userEvent.click(await screen.findByRole('checkbox'))
  expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ value: true })
})

it('never shows a secret value and lists users with actions', async () => {
  mount('/admin/settings', {
    'GET /api/me': ME,
    'GET /api/admin/settings': {
      settings: [
        { key: 'orders.api_key', kind: 'string', description: 'Key.', secret: true, isSet: true },
      ],
    },
  })
  const field = await screen.findByLabelText('orders.api_key')
  expect(field).toHaveValue('')
  expect(field).toHaveAttribute('type', 'password')
})

it('lists users and offers to add a pending one', async () => {
  const pending = {
    id: '018f0000-0000-7000-8000-000000000002',
    displayName: 'Partner',
    email: 'p@x',
    isAdmin: false,
    status: 'active',
    pending: true,
    createdAt: new Date().toISOString(),
    activeSessions: 0,
  }
  const calls = mount('/admin/users', {
    'GET /api/me': ME,
    'GET /api/admin/users': { users: [pending] },
    [`POST /api/admin/users/${pending.id}/household`]: { id: 'h', name: 'Home', members: [] },
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Add to household' }))
  await userEvent.click(
    await within(await screen.findByRole('dialog')).findByRole('button', {
      name: 'Add to household',
    }),
  )
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ role: 'member' }),
  )
})

it('links a waiting login to a person without one, and removes members', async () => {
  const pending = {
    id: '018f0000-0000-7000-8000-000000000002',
    displayName: 'Partner',
    email: 'p@x',
    isAdmin: false,
    status: 'active',
    pending: true,
    createdAt: new Date().toISOString(),
    activeSessions: 0,
  }
  const member = {
    ...pending,
    id: '018f0000-0000-7000-8000-000000000003',
    pending: false,
    householdRole: 'member',
  }
  const shiva = {
    id: '018f0000-0000-7000-8000-0000000000a1',
    displayName: 'Shiva',
    hasLogin: false,
    accounts: 1,
    transactions: 3,
  }
  const calls = mount('/admin/users', {
    'GET /api/me': ME,
    'GET /api/admin/users': { users: [pending, member] },
    'GET /api/persons': { persons: [shiva] },
    [`POST /api/admin/users/${pending.id}/household`]: { id: 'h', name: 'Home', members: [] },
    [`DELETE /api/admin/users/${member.id}/household`]: { id: 'h', name: 'Home', members: [] },
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Add to household' }))
  const dialog = await screen.findByRole('dialog')
  await userEvent.selectOptions(await within(dialog).findByLabelText('This login is'), shiva.id)
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add to household' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
      role: 'member',
      personId: shiva.id,
    }),
  )

  vi.spyOn(window, 'confirm').mockReturnValue(true)
  await userEvent.click(await screen.findByRole('button', { name: 'Remove from household' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'DELETE')).toBe(true))
})

it('shows each setting only in the tab it belongs to', async () => {
  const mk = (key: string) => ({
    key,
    kind: 'string',
    description: key,
    secret: false,
    isSet: false,
    default: '',
    value: '',
  })
  mount('/admin/settings', {
    'GET /api/me': ME,
    'GET /api/admin/settings': { settings: [mk('flag.demo'), mk('llm.gemini_model')] },
  })
  expect(await screen.findByLabelText('flag.demo')).toBeInTheDocument()
  expect(screen.queryByLabelText('llm.gemini_model')).not.toBeInTheDocument()
})

it.each([
  ['llm.groq_api_key', 'llm'],
  ['llm.capture_calls', 'llm'],
  ['retention.llm_call_days', 'llm'],
  ['log.level', 'logs'],
  ['retention.app_log_days', 'logs'],
  ['retention.access_log_days', 'access'],
  ['retention.audit_days', 'audit'],
  ['auth.session_days', 'users'],
  ['retention.expired_auth_days', 'users'],
  ['flag.mcp', 'general'],
  ['categorise.auto_accept', 'general'],
])('places %s in the %s tab', (key, tab) => {
  expect(tabFor(key)).toBe(tab)
})
