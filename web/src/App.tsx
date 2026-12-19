import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Route, Routes } from 'react-router'
import { AppShell } from './components/AppShell'
import { AdminGuard, AdminHome } from './routes/Admin'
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
          <Route index element={<AdminHome />} />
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
