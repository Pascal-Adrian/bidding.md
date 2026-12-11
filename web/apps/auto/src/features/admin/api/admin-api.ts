import { baseApi } from '@bidding/api/base-api'
import type {
  AdminDeal,
  DealReport,
  EventsPage,
  ModeratorActionRequest,
  ModeratorMessage,
  ModeratorThread,
  QueueItem,
  UsersPage,
} from '@/features/admin/types/admin'
import { subscribeTopic } from '@/lib/live-socket'

const USERS_PAGE_SIZE = 50
const EVENTS_PAGE_SIZE = 100

// Cache tags: one 'Admin' type with an id per list. Every action invalidates the lists it
// changes and the event log (each action publishes an event).
const QUEUE = { type: 'Admin' as const, id: 'queue' }
const DEALS = { type: 'Admin' as const, id: 'deals' }
const USERS = { type: 'Admin' as const, id: 'users' }
const EVENTS = { type: 'Admin' as const, id: 'events' }

// The moderation screens (docs/design.md, Admin — moderation). Reviewing uses catalog's
// /api/admin/listings, deal actions messaging's /api/admin/threads, the rest the admin module.
const adminApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getReviewQueue: build.query<QueueItem[], void>({
      query: () => '/admin/review-queue',
      transformResponse: (r: { listings: QueueItem[] }) => r.listings,
      providesTags: [QUEUE],
    }),
    // startsAt/endsAt: a new auction window, when the seller's proposed start has passed.
    approveListing: build.mutation<void, { listingId: string; startsAt?: string; endsAt?: string }>({
      query: ({ listingId, startsAt, endsAt }) => ({
        url: `/admin/listings/${listingId}/approve`,
        method: 'POST',
        body: startsAt && endsAt ? { startsAt, endsAt } : {},
      }),
      invalidatesTags: [QUEUE, EVENTS],
    }),
    rejectListing: build.mutation<void, { listingId: string; reason: string }>({
      query: ({ listingId, reason }) => ({ url: `/admin/listings/${listingId}/reject`, method: 'POST', body: { reason } }),
      invalidatesTags: [QUEUE, EVENTS],
    }),

    getDeals: build.query<AdminDeal[], void>({
      query: () => '/admin/deals',
      transformResponse: (r: { deals: AdminDeal[] }) => r.deals,
      providesTags: [DEALS],
    }),
    getDealReports: build.query<DealReport[], string>({
      query: (threadId) => `/admin/deals/${threadId}/reports`,
      transformResponse: (r: { reports: DealReport[] }) => r.reports,
      providesTags: [DEALS],
    }),
    // The thread as a moderator sees it (every message, with report counts). New messages
    // arrive on the WebSocket topic thread:<id>, which moderators may watch, and are appended.
    getModeratorThread: build.query<ModeratorThread, string>({
      query: (threadId) => `/threads/${threadId}`,
      providesTags: (_r, _e, threadId) => [{ type: 'Thread', id: threadId }],
      async onCacheEntryAdded(threadId, { updateCachedData, cacheDataLoaded, cacheEntryRemoved }) {
        try {
          await cacheDataLoaded
        } catch {
          return
        }
        const unsubscribe = subscribeTopic(`thread:${threadId}`, (message) => {
          if (message.type !== 'message') {
            return
          }
          const m = message as unknown as ModeratorMessage
          updateCachedData((draft) => {
            if (!draft.messages.some((x) => x.id === m.id)) {
              draft.messages.push({ id: m.id, authorId: m.authorId, authorRole: m.authorRole, body: m.body, createdAt: m.createdAt })
            }
          })
        })
        await cacheEntryRemoved
        unsubscribe()
      },
    }),
    postModeratorMessage: build.mutation<ModeratorMessage, { threadId: string; body: string }>({
      query: ({ threadId, body }) => ({ url: `/threads/${threadId}/messages`, method: 'POST', body: { body } }),
      async onQueryStarted({ threadId }, { dispatch, queryFulfilled }) {
        try {
          const { data } = await queryFulfilled
          dispatch(
            adminApi.util.updateQueryData('getModeratorThread', threadId, (draft) => {
              if (!draft.messages.some((x) => x.id === data.id)) {
                draft.messages.push(data)
              }
            }),
          )
        } catch {
          // shown by the composer from the mutation's error state
        }
      },
    }),
    takeModeratorAction: build.mutation<void, ModeratorActionRequest>({
      query: ({ threadId, ...body }) => ({ url: `/admin/threads/${threadId}/actions`, method: 'POST', body }),
      // The action posts a Moderator note in the thread and may suspend a user.
      invalidatesTags: (_r, _e, { threadId }) => [DEALS, USERS, EVENTS, { type: 'Thread', id: threadId }],
    }),

    getUsers: build.infiniteQuery<UsersPage, string, number>({
      infiniteQueryOptions: {
        initialPageParam: 1,
        getNextPageParam: (last) => (last.page * last.pageSize < last.total ? last.page + 1 : undefined),
      },
      query: ({ queryArg, pageParam }) => {
        const params = new URLSearchParams({ page: String(pageParam), pageSize: String(USERS_PAGE_SIZE) })
        if (queryArg) {
          params.set('q', queryArg)
        }
        return `/admin/users?${params.toString()}`
      },
      providesTags: [USERS],
    }),
    suspendUser: build.mutation<void, { userId: string; days: number; note: string }>({
      query: ({ userId, days, note }) => ({ url: `/admin/users/${userId}/suspend`, method: 'POST', body: { days, note } }),
      invalidatesTags: [USERS, EVENTS],
    }),
    reactivateUser: build.mutation<void, string>({
      query: (userId) => ({ url: `/admin/users/${userId}/reactivate`, method: 'POST' }),
      invalidatesTags: [USERS, EVENTS],
    }),

    getEvents: build.infiniteQuery<EventsPage, void, number | null>({
      infiniteQueryOptions: {
        initialPageParam: null,
        getNextPageParam: (last) => last.nextBefore ?? undefined,
      },
      query: ({ pageParam }) => {
        const params = new URLSearchParams({ limit: String(EVENTS_PAGE_SIZE) })
        if (pageParam) {
          params.set('before', String(pageParam))
        }
        return `/admin/events?${params.toString()}`
      },
      providesTags: [EVENTS],
    }),
  }),
})

export const {
  useGetReviewQueueQuery,
  useApproveListingMutation,
  useRejectListingMutation,
  useGetDealsQuery,
  useGetDealReportsQuery,
  useGetModeratorThreadQuery,
  usePostModeratorMessageMutation,
  useTakeModeratorActionMutation,
  useGetUsersInfiniteQuery,
  useSuspendUserMutation,
  useReactivateUserMutation,
  useGetEventsInfiniteQuery,
} = adminApi
