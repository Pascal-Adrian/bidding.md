import type { ReactElement, ReactNode } from 'react'
import { Provider as ReduxProvider } from 'react-redux'
import { render, type RenderOptions } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { setupStore, type AppStore } from '@/app/store'

type Options = Omit<RenderOptions, 'wrapper'> & {
  store?: AppStore
}

// renderWithProviders renders ui inside a fresh Redux store and returns the
// store and a userEvent instance alongside the usual Testing Library queries.
export function renderWithProviders(ui: ReactElement, { store = setupStore(), ...options }: Options = {}) {
  function Wrapper({ children }: { children: ReactNode }) {
    return <ReduxProvider store={store}>{children}</ReduxProvider>
  }

  return { store, user: userEvent.setup(), ...render(ui, { wrapper: Wrapper, ...options }) }
}
