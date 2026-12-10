import { usePlaceBidMutation } from '@/features/auction/api/auction-api'
import type { AuctionView } from '@/features/auction/types/auction'
import { bidErrorKey } from '@/features/auction/utils/bid'
import type { MessageKey } from '@/lib/i18n'

// usePlaceBid is the bid action shared by the BidSheet and the BidPanel: it sends the amount in
// the auction's currency (the API refuses any other) and turns a refusal into a message key.
export function usePlaceBid(auction: AuctionView) {
  const [placeBid, { isLoading, error, reset }] = usePlaceBidMutation()

  // place resolves to true when the bid was accepted.
  const place = async (amount: number): Promise<boolean> => {
    try {
      await placeBid({ auctionId: auction.id, amount, currency: auction.currency }).unwrap()
      return true
    } catch {
      return false // the message comes from the mutation's error state
    }
  }

  const errorKey: MessageKey | undefined = error ? bidErrorKey(error) : undefined
  return { place, isPlacing: isLoading, errorKey, reset }
}
