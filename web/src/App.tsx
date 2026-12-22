import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Route, Routes } from 'react-router'
import { AppShell } from './components/AppShell'
import { AdminGuard, AdminLayout } from './routes/Admin'
import { Jobs } from './routes/admin/Jobs'
import { Logs } from './routes/admin/Logs'
import { Overview } from './routes/admin/Overview'
import { Settings } from './routes/admin/Settings'
import { Access, Audit } from './routes/admin/Trail'
import { Users } from './routes/admin/Users'
import { Login } from './routes/Login'
import { Profile } from './routes/Profile'
import { Bills, Flow, Goals, Home, NotFound, Review, Statements, Trends } from './routes/pages'

export const queryClient = new QueryClient({
  defaultOptions: { queries: { refetchOnWindowFocus: false } },
})

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<AppShell />}>
        <Route index element={<Home />} />
        <Route path="flow" element={<Flow />} />
        <Route path="trends" element={<Trends />} />
        <Route path="bills" element={<Bills />} />
        <Route path="goals" element={<Goals />} />
        <Route path="statements" element={<Statements />} />
        <Route path="review" element={<Review />} />
        <Route path="profile" element={<Profile />} />
        <Route path="admin" element={<AdminGuard />}>
          <Route element={<AdminLayout />}>
            <Route index element={<Overview />} />
            <Route path="logs" element={<Logs />} />
            <Route path="jobs" element={<Jobs />} />
            <Route path="settings" element={<Settings />} />
            <Route path="users" element={<Users />} />
            <Route path="audit" element={<Audit />} />
            <Route path="access" element={<Access />} />
          </Route>
        </Route>
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  )
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <AppRoutes />
      </BrowserRouter>
    </QueryClientProvider>
  )
}
