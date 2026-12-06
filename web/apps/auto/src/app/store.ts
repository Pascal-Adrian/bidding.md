import { configureStore } from '@reduxjs/toolkit'
import { baseApi } from '@bidding/api/base-api'

// One RTK Query API (web/packages/api); features inject their endpoints into it.
export const store = configureStore({
  reducer: {
    [baseApi.reducerPath]: baseApi.reducer,
  },
  middleware: (getDefaultMiddleware) => getDefaultMiddleware().concat(baseApi.middleware),
})

export type RootState = ReturnType<typeof store.getState>
export type AppDispatch = typeof store.dispatch
