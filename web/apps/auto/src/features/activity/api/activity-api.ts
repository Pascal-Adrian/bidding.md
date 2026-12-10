import { baseApi } from '@bidding/api/base-api'
import type { MyBid, MyCar, WatchlistPage } from '@/features/activity/types/activity'

const WATCH_PAGE_SIZE = 24

// My activity: GET /api/me/bids, /api/me/cars, /api/me/watchlist and the Relist action
// (POST /api/listings/{id}/relist, a Prototype clone of an unsold car into a new draft).
const activityApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getMyBids: build.query<MyBid[], void>({
      query: () => '/me/bids',
      transformResponse: (r: { bids: MyBid[] }) => r.bids,
      providesTags: ['Activity'],
    }),
    getMyCars: build.query<MyCar[], void>({
      query: () => '/me/cars',
      transformResponse: (r: { cars: MyCar[] }) => r.cars,
      providesTags: ['Activity'],
    }),
    getWatchlist: build.infiniteQuery<WatchlistPage, void, number>({
      infiniteQueryOptions: {
        initialPageParam: 1,
        getNextPageParam: (last, _all, lastParam) =>
          last.page * last.pageSize < last.total ? lastParam + 1 : undefined,
      },
      query: ({ pageParam }) => `/me/watchlist?sort=ending_soonest&page=${pageParam}&pageSize=${WATCH_PAGE_SIZE}`,
      providesTags: ['Watchlist'],
    }),
    relistCar: build.mutation<{ id: string }, string>({
      query: (listingId) => ({ url: `/listings/${listingId}/relist`, method: 'POST' }),
      invalidatesTags: ['Activity'],
    }),
  }),
})

export const { useGetMyBidsQuery, useGetMyCarsQuery, useGetWatchlistInfiniteQuery, useRelistCarMutation } = activityApi
