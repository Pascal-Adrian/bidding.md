import { baseApi } from '@bidding/api/base-api'

// PUT / DELETE /api/me/watchlist/{listingID}. Shared because the heart is on every listing card
// (auctions list, My activity → Watching), not in one feature. Both are idempotent. The
// Watching tab's list (tag Watchlist) refetches after a change.
const watchlistApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    setWatched: build.mutation<void, { listingId: string; watched: boolean }>({
      query: ({ listingId, watched }) => ({
        url: `/me/watchlist/${listingId}`,
        method: watched ? 'PUT' : 'DELETE',
      }),
      invalidatesTags: ['Watchlist'],
    }),
  }),
})

export const { useSetWatchedMutation } = watchlistApi
