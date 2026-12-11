import { createApi, fetchBaseQuery } from '@reduxjs/toolkit/query/react'

// Cache tags shared by every feature. Add a tag here when a feature needs a new one.
export const tagTypes = [
  'Health',
  'Me',
  'Auction',
  'Bids',
  'Listing',
  'Notifications',
  'Activity',
  'Watchlist',
  'Sessions',
  'Deal',
  'Thread',
  'Admin',
] as const

// baseApi is the single RTK Query API of the app. It has no endpoints of its own:
// each feature adds them with baseApi.injectEndpoints in features/<feature>/api/.
// Types and endpoints are hand-written; api/openapi.yaml is documentation only.
export const baseApi = createApi({
  reducerPath: 'api',
  // Same origin as the page. Resolved to an absolute URL because Node's fetch (used
  // by Vitest + MSW) rejects relative URLs; in the browser it is the same as '/api'.
  baseQuery: fetchBaseQuery({
    baseUrl: new URL('/api', window.location.origin).href,
    credentials: 'include',
  }),
  tagTypes,
  endpoints: () => ({}),
})
