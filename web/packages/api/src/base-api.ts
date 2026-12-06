import { createApi, fetchBaseQuery } from '@reduxjs/toolkit/query/react'

// Cache tags shared by every feature. Add a tag here when a feature needs a new one.
export const tagTypes = ['Health'] as const

// baseApi is the single RTK Query API of the app. It has no endpoints of its own:
// each feature adds them with baseApi.injectEndpoints in features/<feature>/api/.
// Types and endpoints are hand-written; api/openapi.yaml is documentation only.
export const baseApi = createApi({
  reducerPath: 'api',
  baseQuery: fetchBaseQuery({ baseUrl: '/api', credentials: 'include' }),
  tagTypes,
  endpoints: () => ({}),
})
