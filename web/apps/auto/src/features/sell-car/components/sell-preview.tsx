import { Check } from 'lucide-react'
import { ListingCard } from '@/components/listing-card'
import { previewCard, type CarValues, type PriceValues } from '@/features/sell-car/utils/form'
import type { Rates } from '@/lib/money'
import { t, type MessageKey } from '@/lib/i18n'

const TIPS: MessageKey[] = ['sell.tip.photos', 'sell.tip.highlights', 'sell.tip.noReserve']

type SellPreviewProps = {
  car: CarValues
  price: PriceValues
  photoUrl: string | null
  rates?: Rates
  now: Date
}

// SellPreview is the desktop column (340 px, sticky): the ListingCard built from the form as
// buyers will see it before the start, then tips.
export function SellPreview({ car, price, photoUrl, rates, now }: SellPreviewProps) {
  return (
    <aside className="sticky top-24 hidden w-85 flex-none flex-col gap-6 lg:flex" aria-labelledby="sell-preview">
      <div className="flex flex-col gap-3">
        <h2 id="sell-preview" className="text-sm font-semibold text-muted">
          {t('sell.preview.title')}
        </h2>
        <ListingCard card={previewCard(car, price, photoUrl, rates, now)} now={now} rates={rates} />
      </div>
      <ul className="flex flex-col gap-2.5 border-t border-line pt-5 text-sm text-ink-2">
        {TIPS.map((tip) => (
          <li key={tip} className="flex gap-2">
            <Check className="mt-0.5 size-4 flex-none text-accent" aria-hidden />
            {t(tip)}
          </li>
        ))}
      </ul>
    </aside>
  )
}
