import type { MessageKey } from '@/lib/i18n'

// The bid step: €100 (docs/design.md §3), in minor units of the listing's currency, until the
// increment Strategy is exposed by the API. The minimum itself always comes from the API.
export const STEP_MINOR = 100_00

// The quick buttons: +€100, +€250, +€500.
export const QUICK_ADDS_MINOR = [100_00, 250_00, 500_00]

// The largest bid the API accepts (bidding.MaxBidMinor).
export const MAX_BID_MINOR = 100_000_000_00

// parseBid reads the bid input in currency units: spaces and commas are thousands separators,
// "." is the decimal point (at most 2 decimals: "5200.50" is 5,200.50, never 520,050).
// Returns minor units; empty or anything else → undefined.
export function parseBid(text: string): number | undefined {
  const match = /^(\d{1,12})(?:\.(\d{1,2}))?$/.exec(text.replace(/[\s,]/g, ''))
  if (!match) {
    return undefined
  }
  const [, units, cents = ''] = match
  return Number(units) * 100 + Number(cents.padEnd(2, '0'))
}

// The error codes of POST /api/auctions/{id}/bids (api/openapi.yaml) and what the bidder reads.
const bidErrors: Record<string, MessageKey> = {
  unauthenticated: 'bid.error.unauthenticated',
  verification_required: 'bid.error.verificationRequired',
  bidding_banned: 'bid.error.banned',
  own_auction: 'bid.error.ownAuction',
  bid_limit: 'bid.error.bidLimit',
  below_minimum: 'bid.error.belowMinimum',
  auction_not_open: 'bid.error.notOpen',
  rate_limited: 'bid.error.rateLimited',
}

// bidErrorKey maps a failed placeBid to its message: the API's stable error code
// (ErrorResponse), or a generic message for network errors and anything unexpected.
export function bidErrorKey(error: unknown): MessageKey {
  return errorKey(error, bidErrors, 'bid.error.generic')
}

// The codes of POST /api/auctions/{id}/buy-now that read differently from a bid's.
const buyNowErrors: Record<string, MessageKey> = {
  ...bidErrors,
  own_auction: 'buyNow.error.ownAuction',
  bid_limit: 'buyNow.error.limit',
  auction_not_open: 'buyNow.error.notOpen',
  buy_now_closed: 'buyNow.error.closed',
}

export function buyNowErrorKey(error: unknown): MessageKey {
  return errorKey(error, buyNowErrors, 'buyNow.error.generic')
}

function errorKey(error: unknown, keys: Record<string, MessageKey>, fallback: MessageKey): MessageKey {
  if (typeof error === 'object' && error !== null && 'data' in error) {
    const code = (error.data as { error?: { code?: string } } | undefined)?.error?.code
    if (code && code in keys) {
      return keys[code]
    }
  }
  return fallback
}
