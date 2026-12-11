import { Navigate, Outlet } from 'react-router'
import { useGetMeQuery } from '@/features/auth/api/auth-api'

// RequireAdmin is a layout route inside RequireAuth for the moderation pages: users who aren't
// admins are sent to the auctions page (the API refuses them with 403 anyway).
export function RequireAdmin() {
  const { data: user } = useGetMeQuery() // already loaded by RequireAuth
  if (user?.role !== 'admin') {
    return <Navigate to="/" replace />
  }
  return <Outlet />
}
