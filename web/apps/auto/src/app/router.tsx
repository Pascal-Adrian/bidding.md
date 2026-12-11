import { createBrowserRouter } from 'react-router'
import { MainErrorFallback } from '@/components/errors/main-error-fallback'

// Route modules are loaded lazily, so each page is its own chunk.
export const router = createBrowserRouter([
  {
    path: '/',
    lazy: async () => ({ Component: (await import('@/app/routes/home')).HomeRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    path: '/auctions/:auctionId',
    lazy: async () => ({ Component: (await import('@/app/routes/auction')).AuctionRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    // Pages that need a session: RequireAuth sends visitors to /login and back.
    lazy: async () => ({ Component: (await import('@/features/auth/components/require-auth')).RequireAuth }),
    ErrorBoundary: MainErrorFallback,
    children: [
      {
        path: '/sell/:listingId?',
        lazy: async () => ({ Component: (await import('@/app/routes/sell')).SellRoute }),
      },
      {
        path: '/activity',
        lazy: async () => ({ Component: (await import('@/app/routes/activity')).ActivityRoute }),
      },
      {
        path: '/notifications',
        lazy: async () => ({ Component: (await import('@/app/routes/notifications')).NotificationsRoute }),
      },
      {
        path: '/deals/:auctionId',
        lazy: async () => ({ Component: (await import('@/app/routes/deal')).DealRoute }),
      },
      {
        path: '/account',
        lazy: async () => ({ Component: (await import('@/app/routes/account')).AccountRoute }),
      },
      {
        // Moderation: admins only (RequireAdmin sends everyone else to the auctions page).
        lazy: async () => ({ Component: (await import('@/features/auth/components/require-admin')).RequireAdmin }),
        children: [
          {
            path: '/admin',
            lazy: async () => ({ Component: (await import('@/app/routes/admin')).AdminRoute }),
          },
        ],
      },
    ],
  },
  {
    path: '/login',
    lazy: async () => ({ Component: (await import('@/app/routes/auth/login')).LoginRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    path: '/register',
    lazy: async () => ({ Component: (await import('@/app/routes/auth/register')).RegisterRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    path: '/reset-password',
    lazy: async () => ({ Component: (await import('@/app/routes/auth/reset-password')).ResetPasswordRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    path: '/terms',
    lazy: async () => ({ Component: (await import('@/app/routes/legal')).TermsRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    path: '/privacy',
    lazy: async () => ({ Component: (await import('@/app/routes/legal')).PrivacyRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    path: '/how-it-works',
    lazy: async () => ({ Component: (await import('@/app/routes/how-it-works')).HowItWorksRoute }),
    ErrorBoundary: MainErrorFallback,
  },
  {
    // Any other URL: a "Page not found" page, not the error boundary.
    path: '*',
    lazy: async () => ({ Component: (await import('@/app/routes/not-found')).NotFoundRoute }),
    ErrorBoundary: MainErrorFallback,
  },
])
