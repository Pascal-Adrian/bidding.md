import { Suspense, type ReactNode } from 'react'
import { Provider as ReduxProvider } from 'react-redux'
import { store } from '@/app/store'
import { ErrorBoundary } from '@/components/errors/error-boundary'
import { MainErrorFallback } from '@/components/errors/main-error-fallback'
import { t } from '@/lib/i18n'

type AppProviderProps = {
  children: ReactNode
}

export function AppProvider({ children }: AppProviderProps) {
  return (
    <Suspense
      fallback={
        <div className="flex min-h-dvh items-center justify-center text-muted">
          {t('app.loading')}
        </div>
      }
    >
      <ErrorBoundary fallback={<MainErrorFallback />}>
        <ReduxProvider store={store}>{children}</ReduxProvider>
      </ErrorBoundary>
    </Suspense>
  )
}
