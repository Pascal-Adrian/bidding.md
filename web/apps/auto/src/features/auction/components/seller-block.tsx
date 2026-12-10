import { UserRound } from 'lucide-react'
import type { AuctionView } from '@/features/auction/types/auction'
import { t } from '@/lib/i18n'

const yearFormat = new Intl.DateTimeFormat('en-US', { year: 'numeric' })

// SellerBlock is "From the seller" (docs/design.md §4): the description, then the seller row.
// Users have no public name yet, so the row says "Seller" with their verification and how long
// they have been a member, next to a neutral avatar instead of initials.
export function SellerBlock({ auction }: { auction: AuctionView }) {
  const { emailVerified, phoneVerified, memberSince } = auction.seller
  const verified =
    emailVerified && phoneVerified
      ? t('auction.sellerVerified')
      : emailVerified
        ? t('seller.emailVerified')
        : phoneVerified
          ? t('seller.phoneVerified')
          : undefined

  return (
    <section aria-labelledby="seller-title">
      <h2 id="seller-title" className="mb-1.5 text-[17px] font-bold md:text-[19px]">
        {t('auction.fromSeller')}
      </h2>
      <p className="max-w-170 text-sm whitespace-pre-line text-ink-2 md:text-[15px]">{auction.description}</p>
      <p className="mt-2.5 flex items-center gap-2.5 text-sm md:mt-3 md:text-[15px]">
        <span className="flex size-9 flex-none items-center justify-center rounded-full bg-surface md:size-10" aria-hidden>
          <UserRound className="size-4.5 text-ink-2" />
        </span>
        <span>
          <b>{t('seller.name')}</b>
          {verified && <span className="text-muted"> · {verified}</span>}
          <span className="text-muted">
            {' '}
            · {t('seller.memberSince', { year: yearFormat.format(new Date(memberSince)) })}
          </span>
        </span>
      </p>
    </section>
  )
}
