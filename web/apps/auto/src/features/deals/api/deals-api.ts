import { baseApi } from '@bidding/api/base-api'
import type { Deal, FeeProvider, Order, Thread, ThreadMessage, ThreadView } from '@/features/deals/types/deal'
import { subscribeTopic } from '@/lib/live-socket'

type OfferArg = { auctionId: string; amount: number; currency: Deal['currency'] }

// The deal page: the order (checkout), the deal (negotiation, second-chance offer) and the
// buyer–seller thread. Order and deal mutations answer with the new state, which replaces the
// cached one; anything else refetches through the Deal tag.
const dealsApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getOrder: build.query<Order, string>({
      query: (auctionId) => `/auctions/${auctionId}/order`,
      providesTags: ['Deal'],
    }),
    getDeal: build.query<Deal, string>({
      query: (auctionId) => `/auctions/${auctionId}/deal`,
      providesTags: ['Deal'],
    }),
    setStep: build.mutation<Order, { order: Order; step: number; done: boolean }>({
      query: ({ order, step, done }) => ({ url: `/orders/${order.id}/steps/${step}`, method: 'PUT', body: { done } }),
      // Ticks at once; put back if the request fails.
      async onQueryStarted({ order, step, done }, { dispatch, queryFulfilled }) {
        const patch = dispatch(
          dealsApi.util.updateQueryData('getOrder', order.auctionId, (draft) => {
            draft.checklist.steps[step - 1] = done
          }),
        )
        try {
          const { data } = await queryFulfilled
          dispatch(dealsApi.util.upsertQueryData('getOrder', order.auctionId, data))
        } catch {
          patch.undo()
        }
      },
    }),
    confirmOrder: build.mutation<Order, Order>({
      query: (order) => ({ url: `/orders/${order.id}/confirm`, method: 'POST' }),
      invalidatesTags: ['Deal', 'Activity'],
    }),
    backOut: build.mutation<void, Order>({
      query: (order) => ({ url: `/orders/${order.id}/back-out`, method: 'POST' }),
      invalidatesTags: ['Deal', 'Activity'],
    }),
    payFee: build.mutation<Order['fee'], { order: Order; provider: FeeProvider }>({
      query: ({ order, provider }) => ({ url: `/orders/${order.id}/fee`, method: 'POST', body: { provider } }),
      invalidatesTags: ['Deal'],
    }),
    makeOffer: build.mutation<Deal, OfferArg>({
      query: ({ auctionId, amount, currency }) => ({
        url: `/auctions/${auctionId}/deal/offer`,
        method: 'POST',
        body: { amount, currency },
      }),
      invalidatesTags: ['Deal'],
    }),
    acceptDeal: build.mutation<Deal, string>({
      query: (auctionId) => ({ url: `/auctions/${auctionId}/deal/accept`, method: 'POST' }),
      invalidatesTags: ['Deal', 'Activity'],
    }),
    declineDeal: build.mutation<Deal, string>({
      query: (auctionId) => ({ url: `/auctions/${auctionId}/deal/decline`, method: 'POST' }),
      invalidatesTags: ['Deal', 'Activity'],
    }),

    // The caller's threads; the page picks the one of its auction.
    getThreads: build.query<Thread[], void>({
      query: () => '/threads',
      transformResponse: (r: { threads: Thread[] }) => r.threads,
      providesTags: ['Thread'],
    }),
    // A thread with its messages. New messages (either side's, or a moderator's) arrive on the
    // WebSocket topic thread:<id> and are appended to this cache entry, so the page has one
    // source for the list; a message already there (our own, added after POST) isn't repeated.
    getThread: build.query<ThreadView, string>({
      query: (threadId) => `/threads/${threadId}`,
      providesTags: ['Thread'],
      async onCacheEntryAdded(threadId, { updateCachedData, cacheDataLoaded, cacheEntryRemoved }) {
        try {
          await cacheDataLoaded
        } catch {
          return // the thread didn't load (403, 404): nothing to listen for
        }
        const unsubscribe = subscribeTopic(`thread:${threadId}`, (message) => {
          if (message.type !== 'message') {
            return
          }
          const m = message as unknown as ThreadMessage & { threadId: string }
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
    sendMessage: build.mutation<ThreadMessage, { threadId: string; body: string }>({
      query: ({ threadId, body }) => ({ url: `/threads/${threadId}/messages`, method: 'POST', body: { body } }),
      async onQueryStarted({ threadId }, { dispatch, queryFulfilled }) {
        try {
          const { data } = await queryFulfilled
          dispatch(
            dealsApi.util.updateQueryData('getThread', threadId, (draft) => {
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
    reportMessage: build.mutation<void, { threadId: string; messageId: string; reason: string }>({
      query: ({ threadId, messageId, reason }) => ({
        url: `/threads/${threadId}/messages/${messageId}/report`,
        method: 'POST',
        body: { reason },
      }),
    }),
  }),
})

export const {
  useGetOrderQuery,
  useGetDealQuery,
  useSetStepMutation,
  useConfirmOrderMutation,
  useBackOutMutation,
  usePayFeeMutation,
  useMakeOfferMutation,
  useAcceptDealMutation,
  useDeclineDealMutation,
  useGetThreadsQuery,
  useGetThreadQuery,
  useSendMessageMutation,
  useReportMessageMutation,
} = dealsApi
