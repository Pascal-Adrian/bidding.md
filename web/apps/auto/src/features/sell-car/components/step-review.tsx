import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { formatLocation } from '@/config/regions'
import { SellFooter } from '@/features/sell-car/components/sell-footer'
import { carTitle, whole, type CarValues, type PriceValues } from '@/features/sell-car/utils/form'
import type { StepIndex } from '@/features/sell-car/utils/steps'
import { formatAmount, type Currency } from '@/lib/money'
import { t, type MessageKey } from '@/lib/i18n'

const reviewSchema = z.object({
  // Checked only here: the API has no field for it (the obligation is in the Terms).
  confirm: z.boolean().refine((v) => v, t('sell.error.confirm')),
})
type ReviewValues = z.infer<typeof reviewSchema>

type StepReviewProps = {
  car: CarValues
  price: PriceValues
  photoCount: number
  onEdit: (step: StepIndex) => void
  onBack: () => void
  onSubmit: () => void
  busy: boolean
  error?: string
}

const grouped = new Intl.NumberFormat('en-US')
const amount = (text: string, currency: Currency) => formatAmount({ amountMinor: whole(text) * 100, currency })

// StepReview is step 4: summary rows with "Edit" (jumps back to the step), the ownership and
// obligation checkbox, then "Submit for review".
export function StepReview({ car, price, photoCount, onEdit, onBack, onSubmit, busy, error }: StepReviewProps) {
  const {
    register,
    handleSubmit,
    formState: { errors, isValid },
  } = useForm<ReviewValues>({ resolver: zodResolver(reviewSchema), defaultValues: { confirm: false }, mode: 'onChange' })

  const rows: { label: MessageKey; value: string; step: StepIndex }[] = [
    { label: 'sell.summary.car', value: carTitle(car), step: 0 },
    {
      label: 'sell.summary.details',
      value: [
        t('specs.km', { km: grouped.format(whole(car.mileageKm)) }),
        t(`vehicle.fuel.${car.fuel}` as MessageKey),
        t(`vehicle.gearbox.${car.gearbox}` as MessageKey),
        `${car.powerHp} hp`,
      ].join(' · '),
      step: 0,
    },
    { label: 'sell.summary.location', value: formatLocation(car.region, car.sector), step: 0 },
    { label: 'sell.summary.startPrice', value: amount(price.startPrice, price.currency), step: 1 },
    {
      label: 'sell.summary.reserve',
      value: price.reserve === 'reserve' ? t('sell.summary.hiddenReserve', { amount: amount(price.reservePrice, price.currency) }) : t('sell.noReserve'),
      step: 1,
    },
    { label: 'sell.summary.duration', value: t('sell.duration', { count: Number(price.duration) }), step: 1 },
    { label: 'sell.summary.photos', value: t('sell.summary.photoCount', { count: photoCount }), step: 2 },
  ]

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-5">
      <div>
        <h2 className="text-xl font-extrabold">{t('sell.review.title')}</h2>
        <p className="mt-1 text-sm text-ink-2">{t('sell.review.subtitle')}</p>
      </div>

      <dl className="divide-y divide-line border-y border-line">
        {rows.map((row) => (
          <div key={row.label} className="flex items-center gap-3 py-2.5">
            <dt className="w-28 flex-none text-sm text-muted md:w-36">{t(row.label)}</dt>
            <dd className="min-w-0 flex-1 font-semibold">{row.value}</dd>
            <dd>
              <button
                type="button"
                onClick={() => onEdit(row.step)}
                className="flex h-11 cursor-pointer items-center px-2 text-sm font-semibold text-accent"
                aria-label={t('sell.editRow', { row: t(row.label) })}
              >
                {t('sell.edit')}
              </button>
            </dd>
          </div>
        ))}
      </dl>

      {/* docs/design.md §4 Forms: native 18 px checkbox, whole label clickable, ≥ 44 px row. */}
      <label className="flex min-h-11 cursor-pointer items-start gap-2.5 py-1 text-sm text-ink-2">
        <input type="checkbox" className="mt-px size-4.5 flex-none accent-accent" aria-invalid={errors.confirm ? true : undefined} {...register('confirm')} />
        <span>{t(price.reserve === 'reserve' ? 'sell.confirmReserve' : 'sell.confirmNoReserve')}</span>
      </label>

      <SellFooter
        onBack={onBack}
        primaryLabel={t('sell.submitForReview')}
        primaryDisabled={!isValid}
        busy={busy}
        error={error}
      />
    </form>
  )
}
