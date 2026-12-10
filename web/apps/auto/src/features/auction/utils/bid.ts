import type { MessageKey } from '@/lib/i18n'

// The bid step: €100 (docs/design.md §3), in minor units of the listing's currency, until the
// increment Strategy is exposed by the API. The minimum itself always comes from the API.
export const STEP_MINOR = 100_00

// The quick buttons: +€100, +€250, +€500.
export const QUICK_ADDS_MINOR = [100_00, 250_00, 500_00]

// The largest bid the API accepts (bidding.MaxBidMinor).
export const MAX_BID_MINOR = 100_000_000_00

// parseBid reads the bid input: whole currency units, spaces and thousands commas ignored.
// Empty or anything else → undefined.
export function parseBid(text: string): number | undefined {
  const digits = text.replace(/[\s,.]/g, '')
  if (!/^\d{1,12}$/.test(digits)) {
    return undefined
  }
  return Number(digits) * 100
}

// The error codes of POST /api/auctions/{id}/bids (api/openapi.yaml) and what the bidder reads.
const bidErrors: Record<string, MessageKey> = {
  unauthenticated: 'bid.error.unauthenticated',
  verification_required: 'bid.error.verificationRequired',
  own_auction: 'bid.error.ownAuction',
  bid_limit: 'bid.error.bidLimit',
  below_minimum: 'bid.error.belowMinimum',
  auction_not_open: 'bid.error.notOpen',
  rate_limited: 'bid.error.rateLimited',
}

// bidErrorKey maps a failed placeBid to its message: the API's stable error code
// (ErrorResponse), or a generic message for network errors and anything unexpected.
export function bidErrorKey(error: unknown): MessageKey {
  if (typeof error === 'object' && error !== null && 'data' in error) {
    const code = (error.data as { error?: { code?: string } } | undefined)?.error?.code
    if (code && code in bidErrors) {
      return bidErrors[code]
    }
  }
  return 'bid.error.generic'
}
