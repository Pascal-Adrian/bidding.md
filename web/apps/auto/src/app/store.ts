import { configureStore } from '@reduxjs/toolkit'
import { baseApi } from '@bidding/api/base-api'

// setupStore builds the Redux store. The app uses one instance; tests create a
// fresh one each time so the RTK Query cache never leaks between tests.
// One RTK Query API (web/packages/api); features inject their endpoints into it.
export function setupStore() {
  return configureStore({
    reducer: {
      [baseApi.reducerPath]: baseApi.reducer,
    },
    middleware: (getDefaultMiddleware) => getDefaultMiddleware().concat(baseApi.middleware),
  })
}

export const store = setupStore()

export type AppStore = ReturnType<typeof setupStore>
export type RootState = ReturnType<AppStore['getState']>
export type AppDispatch = AppStore['dispatch']
