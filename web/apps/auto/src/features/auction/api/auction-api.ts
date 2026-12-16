import { baseApi } from '@bidding/api/base-api'
import type {
  AuctionMessage,
  AuctionView,
  BidHistory,
  PlaceBidRequest,
  PlacedBid,
} from '@/features/auction/types/auction'
import { applyLiveMessage } from '@/features/auction/utils/live'
import { subscribeTopic } from '@/lib/live-socket'

const auctionApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    // The public auction page. While it is on screen, the auction's /ws topic updates this
    // cache entry in place (onCacheEntryAdded), so the live strip, countdown and bid panel
    // follow every bid and anti-sniping extension without polling.
    getAuction: build.query<AuctionView, string>({
      query: (id) => `/auctions/${id}`,
      providesTags: (_result, _error, id) => [{ type: 'Auction', id }],
      async onCacheEntryAdded(id, { updateCachedData, cacheDataLoaded, cacheEntryRemoved, dispatch }) {
        try {
          await cacheDataLoaded
        } catch {
          return // the entry was removed (or failed) before the first answer: nothing to follow
        }
        const unsubscribe = subscribeTopic(`auction:${id}`, (message) => {
          let bidsChanged = false
          updateCachedData((draft) => {
            bidsChanged = applyLiveMessage(draft, message as AuctionMessage)
          })
          if (bidsChanged) {
            // Bidder numbers, the minimum bid, counts and the reserve come from the server.
            dispatch(auctionApi.util.invalidateTags([{ type: 'Bids', id }, { type: 'Auction', id }]))
          }
        })
        await cacheEntryRemoved
        unsubscribe()
      },
    }),

    // Public bid history; `mine` marks the caller's bids when logged in.
    getBidHistory: build.query<BidHistory, string>({
      query: (id) => `/auctions/${id}/bids`,
      providesTags: (_result, _error, id) => [{ type: 'Bids', id }],
    }),

    // PlaceBid. The /ws message updates every open page; this one refetches right away too,
    // so the bidder sees "You are the highest bidder" without waiting for the socket.
    placeBid: build.mutation<PlacedBid, PlaceBidRequest>({
      query: ({ auctionId, ...body }) => ({ url: `/auctions/${auctionId}/bids`, method: 'POST', body }),
      invalidatesTags: (_result, _error, { auctionId }) => [
        { type: 'Bids', id: auctionId },
        { type: 'Auction', id: auctionId },
      ],
    }),

    // BuyNow: ends the auction at the listing's buy-now price, with the caller as the buyer.
    // Refetches after a refusal too: it usually means someone bid in the meantime.
    buyNow: build.mutation<PlacedBid, string>({
      query: (auctionId) => ({ url: `/auctions/${auctionId}/buy-now`, method: 'POST' }),
      invalidatesTags: (_result, _error, auctionId) => [
        { type: 'Bids', id: auctionId },
        { type: 'Auction', id: auctionId },
      ],
    }),
  }),
})

export const { useGetAuctionQuery, useGetBidHistoryQuery, usePlaceBidMutation, useBuyNowMutation } = auctionApi
