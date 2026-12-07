import { Navigate, Outlet, useLocation } from 'react-router'
import { useGetMeQuery } from '@/features/auth/api/auth-api'
import { t } from '@/lib/i18n'

// RequireAuth is a layout route for pages that need a session. Without one it
// sends the user to /login with the page they wanted in ?redirectTo=, so the
// login page can bring them back.
export function RequireAuth() {
  const location = useLocation()
  const { data: user, error, isLoading } = useGetMeQuery()

  if (isLoading) {
    return (
      <div role="status" className="flex min-h-dvh items-center justify-center text-muted">
        {t('app.loading')}
      </div>
    )
  }

  // Only a 401 means "not logged in". Anything else (server down, 500) goes to
  // the route's error boundary instead of pretending the user is logged out.
  if (error && !('status' in error && error.status === 401)) {
    throw error
  }

  if (!user) {
    const redirectTo = location.pathname + location.search
    return <Navigate to={`/login?redirectTo=${encodeURIComponent(redirectTo)}`} replace />
  }

  return <Outlet />
}
