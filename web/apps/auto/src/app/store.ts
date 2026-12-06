import { configureStore } from '@reduxjs/toolkit'

// Feature reducers and the RTK Query base API (web/packages/api) are added here
// as they are built. Until then the root reducer is a no-op so the store is valid.
export const store = configureStore({
  reducer: (state: Record<string, never> = {}) => state,
})

export type RootState = ReturnType<typeof store.getState>
export type AppDispatch = typeof store.dispatch
