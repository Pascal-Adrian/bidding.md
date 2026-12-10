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
])
