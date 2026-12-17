import { Link } from 'react-router'
import { ChevronLeft } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { useGetAuctionQuery, useGetBidHistoryQuery } from '@/features/auction/api/auction-api'
import { AuctionSummary } from '@/features/auction/components/auction-summary'
import { BidList } from '@/features/auction/components/bid-list'
import { BidPanel } from '@/features/auction/components/bid-panel'
import { BidSheet } from '@/features/auction/components/bid-sheet'
import { BidStatusRow } from '@/features/auction/components/bid-status-row'
import { BuyNow } from '@/features/auction/components/buy-now'
import { Gallery } from '@/features/auction/components/gallery'
import { LiveStrip } from '@/features/auction/components/live-strip'
import { SellerBlock } from '@/features/auction/components/seller-block'
import { Specs } from '@/features/auction/components/specs'
import { auctionClock } from '@/features/auction/utils/clock'
import { useNow } from '@/hooks/use-now'
import { t } from '@/lib/i18n'
import { useGetRatesQuery } from '@/lib/rates-api'

type AuctionPageProps = {
  auctionId: string
  // Set when nobody is logged in: bid buttons become "Log in to bid" links to it.
  loginHref?: string
}

// AuctionPage is the auction page of docs/design.md §4/§5:
//   phone   — gallery edge to edge with a floating back button, then stacked blocks, and the
//             fixed BidBar + BidSheet;
//   tablet  — breadcrumb, gallery (large + thumbs), content + 300 px sticky BidPanel;
//   desktop — the same with the gallery grid, specs in 2 columns and a 380 px panel.
// The auction query follows /ws while the page is open (auction-api.ts), so everything below
// updates live; the countdown ticks on one clock (useNow).
export function AuctionPage({ auctionId, loginHref }: AuctionPageProps) {
  const auction = useGetAuctionQuery(auctionId)
  const { data: history } = useGetBidHistoryQuery(auctionId)
  const { data: rates } = useGetRatesQuery()
  const now = useNow()

  if (auction.isLoading) {
    return <AuctionSkeleton />
  }
  if (!auction.data) {
    const notFound = auction.error && 'status' in auction.error && auction.error.status === 404
    return (
      <div role="alert" className="flex flex-col items-start gap-3 px-4 py-10 md:px-0">
        <p className="text-ink-2">{t(notFound ? 'auction.notFound' : 'auction.loadError')}</p>
        {notFound ? (
          <Button asChild variant="outline">
            <Link to="/">{t('auction.backToList')}</Link>
          </Button>
        ) : (
          <Button variant="outline" onClick={() => void auction.refetch()}>
            {t('list.retry')}
          </Button>
        )}
      </div>
    )
  }

  const data = auction.data
  const clock = auctionClock(data, now)

  return (
    <div className="pb-[calc(6.5rem+env(safe-area-inset-bottom))] md:pb-0">
      <nav aria-label={t('auction.breadcrumb')} className="mb-3.5 hidden gap-2 text-sm text-muted md:flex">
        <Link to="/" className="hover:text-accent">
          {t('nav.auctions')}
        </Link>
        <span aria-hidden>/</span>
        <span>{data.car.make}</span>
        <span aria-hidden>/</span>
        <span className="text-ink" aria-current="page">
          {data.car.model}
        </span>
      </nav>

      <div className="relative">
        <Link
          to="/"
          aria-label={t('auction.back')}
          className="absolute top-2 left-2 z-10 flex size-11 items-center justify-center md:hidden"
        >
          <span className="flex size-9 items-center justify-center rounded-full bg-bg">
            <ChevronLeft className="size-5" aria-hidden />
          </span>
        </Link>
        <Gallery photos={data.photos} title={data.title} />
      </div>

      <div className="mt-0 flex items-start gap-7 md:mt-6 lg:mt-7 lg:gap-12">
        <div className="min-w-0 flex-1">
          <div className="px-4 pt-4.5 md:px-0 md:pt-0">
            <AuctionSummary auction={data} ended={clock.phase === 'ended'} />
          </div>

          {/* Phone: the live strip and the bid status sit under the title; from tablet up they are in the panel. */}
          <div className="mx-4 mt-3.5 md:hidden">
            <LiveStrip auction={data} clock={clock} rates={rates} />
            <BidStatusRow history={history} rates={rates} className="border-b border-line py-2.5" />
            <div className="mt-3.5 flex flex-col empty:hidden">
              <BuyNow auction={data} clock={clock} rates={rates} loginHref={loginHref} />
            </div>
          </div>

          <div className="flex flex-col gap-5.5 px-4 pt-5.5 md:gap-8 md:px-0 md:pt-8">
            <Specs car={data.car} />
            <SellerBlock auction={data} />
            <BidList history={history} bidCount={data.bidCount} bidderCount={data.bidderCount} now={now} rates={rates} />
          </div>
        </div>

        <BidPanel auction={data} history={history} clock={clock} rates={rates} loginHref={loginHref} />
      </div>

      <BidSheet auction={data} history={history} clock={clock} rates={rates} loginHref={loginHref} />
    </div>
  )
}

function AuctionSkeleton() {
  return (
    <div role="status" aria-label={t('auction.loading')}>
      <Skeleton className="h-72.5 rounded-none md:h-110 md:rounded-[14px] lg:h-117.5" />
      <div className="flex flex-col gap-3 px-4 pt-5 md:px-0">
        <Skeleton className="h-3 w-24" />
        <Skeleton className="h-7 w-3/4" />
        <Skeleton className="h-4 w-1/2" />
        <Skeleton className="mt-3 h-20 w-full" />
      </div>
    </div>
  )
}
