import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { Button } from '@bidding/ui/components/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@bidding/ui/components/dialog'
import { useBuyNowMutation } from '@/features/auction/api/auction-api'
import type { AuctionView } from '@/features/auction/types/auction'
import { buyNowErrorKey } from '@/features/auction/utils/bid'
import type { AuctionClock } from '@/features/auction/utils/clock'
import { bidPrice } from '@/features/auction/utils/price'
import { t } from '@/lib/i18n'
import type { Rates } from '@/lib/money'

type BuyNowProps = {
  auction: AuctionView
  clock: AuctionClock
  rates?: Rates
  loginHref?: string
}

// BuyNow (docs/design.md §4): the outline button for a listing with a buy-now price, with a
// confirmation first because a purchase is binding. Shown only while the API would accept it:
// the auction is open and nobody has bid. A purchase leads to the deal page.
export function BuyNow({ auction, clock, rates, loginHref }: BuyNowProps) {
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [buyNow, { isLoading, error, reset }] = useBuyNowMutation()

  // While the dialog is open it stays, so a refusal ("someone has bid") can still be read.
  const available = clock.open && auction.highBid === null
  if (auction.buyNowPrice === null || (!available && !open)) {
    return null
  }
  const shown = bidPrice(auction.buyNowPrice, auction.currency, rates)
  const label = t('buyNow.button', { amount: shown.main })

  if (loginHref) {
    return (
      <Button asChild variant="outline" size="form" className="font-bold">
        <Link to={loginHref}>{label}</Link>
      </Button>
    )
  }

  const confirm = async () => {
    try {
      await buyNow(auction.id).unwrap()
      await navigate(`/deals/${auction.id}`)
    } catch {
      // the message comes from the mutation's error state
    }
  }

  return (
    <>
      <Button type="button" variant="outline" size="form" className="font-bold" onClick={() => setOpen(true)}>
        {label}
      </Button>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          reset()
        }}
      >
        <DialogContent closeLabel={t('common.close')}>
          <DialogHeader>
            <DialogTitle>{t('buyNow.title', { amount: shown.main })}</DialogTitle>
            <DialogDescription>{t('buyNow.body', { title: auction.title })}</DialogDescription>
          </DialogHeader>
          {shown.sub && <p className="text-sm text-muted tabular-nums">{shown.sub}</p>}
          {error && (
            <p role="alert" className="text-sm text-error">
              {t(buyNowErrorKey(error))}
            </p>
          )}
          <Button type="button" size="form" disabled={isLoading || !available} onClick={() => void confirm()}>
            {t('buyNow.confirm')}
          </Button>
        </DialogContent>
      </Dialog>
    </>
  )
}
