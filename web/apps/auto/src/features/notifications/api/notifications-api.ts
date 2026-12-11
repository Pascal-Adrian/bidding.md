import { baseApi } from '@bidding/api/base-api'
import type { NotificationPage } from '@/features/notifications/types/notification'

const PAGE_SIZE = 20

// GET /api/notifications is a cursor list (older pages with ?before=<id>), so it is an infinite
// query; the unread count for the bell asks for one row only. Marking read invalidates both.
const notificationsApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    listNotifications: build.infiniteQuery<NotificationPage, void, string | null>({
      infiniteQueryOptions: {
        initialPageParam: null,
        getNextPageParam: (lastPage) => lastPage.nextBefore ?? undefined,
      },
      query: ({ pageParam }) => {
        const params = new URLSearchParams({ limit: String(PAGE_SIZE) })
        if (pageParam) {
          params.set('before', pageParam)
        }
        return `/notifications?${params.toString()}`
      },
      providesTags: ['Notifications'],
    }),
    getUnreadCount: build.query<number, void>({
      query: () => '/notifications?limit=1',
      transformResponse: (page: NotificationPage) => page.unreadCount,
      providesTags: ['Notifications'],
    }),
    markNotificationRead: build.mutation<void, string>({
      query: (id) => ({ url: `/notifications/${id}/read`, method: 'POST' }),
      invalidatesTags: ['Notifications'],
    }),
    markAllNotificationsRead: build.mutation<void, void>({
      query: () => ({ url: '/notifications/read-all', method: 'POST' }),
      invalidatesTags: ['Notifications'],
    }),
  }),
})

export const {
  useListNotificationsInfiniteQuery,
  useGetUnreadCountQuery,
  useMarkNotificationReadMutation,
  useMarkAllNotificationsReadMutation,
} = notificationsApi
