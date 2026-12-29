import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Navigate, Route, Routes } from 'react-router'
import { AppShell } from './components/AppShell'
import { PlanLayout, SpendingLayout } from './components/SectionTabs'
import { AdminGuard, AdminLayout } from './routes/Admin'
import { Jobs } from './routes/admin/Jobs'
import { Llm } from './routes/admin/Llm'
import { Logs } from './routes/admin/Logs'
import { Overview } from './routes/admin/Overview'
import { Settings } from './routes/admin/Settings'
import { Telemetry } from './routes/admin/Telemetry'
import { Access, Audit } from './routes/admin/Trail'
import { Users } from './routes/admin/Users'
import { Bills } from './routes/Bills'
import { Flow } from './routes/Flow'
import { Goals } from './routes/Goals'
import { Home } from './routes/Home'
import { Household } from './routes/Household'
import { Login } from './routes/Login'
import { NotFound } from './routes/NotFound'
import { Orders } from './routes/Orders'
import { Profile } from './routes/Profile'
import { Receipt } from './routes/Receipt'
import { Review } from './routes/Review'
import { StatementImport } from './routes/StatementImport'
import { Statements } from './routes/Statements'
import { StoryPage } from './routes/story/StoryPage'
import { Transactions } from './routes/Transactions'
import { Trends } from './routes/Trends'

export const queryClient = new QueryClient({
  defaultOptions: { queries: { refetchOnWindowFocus: false } },
})

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<AppShell />}>
        <Route index element={<Home />} />
        {/* Spending and Plan are tab groups; each page keeps its own URL so old links work. */}
        <Route path="spending" element={<Navigate to="/flow" replace />} />
        <Route element={<SpendingLayout />}>
          <Route path="flow" element={<Flow />} />
          <Route path="trends" element={<Trends />} />
          <Route path="transactions" element={<Transactions />} />
        </Route>
        <Route path="plan" element={<Navigate to="/bills" replace />} />
        <Route element={<PlanLayout />}>
          <Route path="bills" element={<Bills />} />
          <Route path="goals" element={<Goals />} />
        </Route>
        <Route path="story" element={<StoryPage />} />
        <Route path="story/:month" element={<StoryPage />} />
        <Route path="statements" element={<Statements />} />
        <Route path="statements/:id" element={<StatementImport />} />
        <Route path="review" element={<Review />} />
        <Route path="orders" element={<Orders />} />
        <Route path="receipts/:id" element={<Receipt />} />
        <Route path="household" element={<Household />} />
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
            <Route path="llm" element={<Llm />} />
            <Route path="telemetry" element={<Telemetry />} />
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
