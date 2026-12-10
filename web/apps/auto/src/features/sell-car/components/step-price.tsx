import { useEffect } from 'react'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Tabs, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { Field } from '@/features/sell-car/components/field'
import { fieldHelpId } from '@/features/sell-car/utils/steps'
import { SellFooter } from '@/features/sell-car/components/sell-footer'
import type { StepNav } from '@/features/sell-car/components/step-nav'
import { CURRENCIES, DURATIONS, priceSchema, whole, type PriceValues } from '@/features/sell-car/utils/form'
import { CURRENCY_SYMBOL, formatPrice, type Currency, type Rates } from '@/lib/money'
import { t } from '@/lib/i18n'

type StepPriceProps = StepNav<PriceValues> & { rates?: Rates }

const amountBox =
  'flex h-12.5 max-w-90 items-center gap-2 rounded-xl border border-line-strong px-3.5 focus-within:border-accent focus-within:ring-[3px] focus-within:ring-accent/40 has-aria-invalid:border-error'
const amountInput = 'min-w-0 flex-1 border-0 bg-transparent text-lg font-bold tabular-nums outline-none'

// StepPrice is step 2, Price and auction: currency (EUR default), start price with the live
// conversion, reserve (hidden minimum) and duration. All three choices are the segmented
// control (Tabs, default variant).
export function StepPrice({ defaultValues, onValues, rates, onSaveDraft, onContinue, onBack, busy, status, error }: StepPriceProps) {
  const {
    register,
    handleSubmit,
    control,
    subscribe,
    formState: { errors, isValid },
  } = useForm<PriceValues>({ resolver: zodResolver(priceSchema), defaultValues, mode: 'onChange' })

  useEffect(() => subscribe({ formState: { values: true }, callback: ({ values }) => onValues(values) }), [subscribe, onValues])

  const currency = useWatch({ control, name: 'currency' })
  const reserve = useWatch({ control, name: 'reserve' })
  const start = whole(useWatch({ control, name: 'startPrice' }))
  const conversion = rates && start > 0 ? converted({ amountMinor: start * 100, currency }, rates) : undefined

  return (
    <form onSubmit={handleSubmit(onContinue)} noValidate className="flex flex-col gap-5">
      <div>
        <h2 className="text-xl font-extrabold">{t('sell.price.title')}</h2>
        <p className="mt-1 text-sm text-ink-2">{t('sell.price.subtitle')}</p>
      </div>

      <div className="flex flex-col gap-1.5">
        <span id="sell-currency" className="text-sm font-semibold">
          {t('sell.currency')}
        </span>
        <Controller
          control={control}
          name="currency"
          render={({ field }) => (
            <Tabs value={field.value} onValueChange={field.onChange}>
              <TabsList aria-labelledby="sell-currency">
                {CURRENCIES.map((c) => (
                  <TabsTrigger key={c} value={c}>
                    {c === 'MDL' ? c : `${c} ${CURRENCY_SYMBOL[c]}`}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          )}
        />
      </div>

      <Field id="sell-startPrice" label={t('sell.startPrice')} error={errors.startPrice?.message}>
        <div className={amountBox}>
          <span className="font-bold text-muted">{CURRENCY_SYMBOL[currency]}</span>
          <input
            id="sell-startPrice"
            inputMode="numeric"
            autoComplete="off"
            className={amountInput}
            aria-invalid={errors.startPrice ? true : undefined}
            aria-describedby={errors.startPrice ? fieldHelpId('sell-startPrice') : 'sell-startPrice-conversion'}
            {...register('startPrice')}
          />
          <span id="sell-startPrice-conversion" className="text-xs whitespace-nowrap text-muted">
            {conversion}
          </span>
        </div>
      </Field>

      <div className="flex flex-col gap-1.5">
        <span id="sell-reserve" className="text-sm font-semibold">
          {t('sell.reserve')}
        </span>
        <Controller
          control={control}
          name="reserve"
          render={({ field }) => (
            <Tabs value={field.value} onValueChange={field.onChange}>
              <TabsList aria-labelledby="sell-reserve">
                <TabsTrigger value="none">{t('sell.noReserve')}</TabsTrigger>
                <TabsTrigger value="reserve">{t('sell.withReserve')}</TabsTrigger>
              </TabsList>
            </Tabs>
          )}
        />
        {reserve === 'reserve' ? (
          <Field
            id="sell-reservePrice"
            label={t('sell.reservePrice')}
            error={errors.reservePrice?.message}
            hint={t('sell.reserveHint')}
            className="mt-3"
          >
            <div className={amountBox}>
              <span className="font-bold text-muted">{CURRENCY_SYMBOL[currency]}</span>
              <input
                id="sell-reservePrice"
                inputMode="numeric"
                autoComplete="off"
                className={amountInput}
                aria-invalid={errors.reservePrice ? true : undefined}
                aria-describedby={fieldHelpId('sell-reservePrice')}
                {...register('reservePrice', { deps: ['startPrice'] })}
              />
            </div>
          </Field>
        ) : (
          <p className="mt-2 text-[13px] text-muted">{t('sell.noReserveHint')}</p>
        )}
      </div>

      <div className="flex flex-col gap-1.5">
        <span id="sell-duration" className="text-sm font-semibold">
          {t('sell.durationLabel')}
        </span>
        <Controller
          control={control}
          name="duration"
          render={({ field }) => (
            <Tabs value={field.value} onValueChange={field.onChange}>
              <TabsList aria-labelledby="sell-duration">
                {DURATIONS.map((d) => (
                  <TabsTrigger key={d} value={String(d)}>
                    {t('sell.duration', { count: d })}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          )}
        />
        <p className="text-[13px] text-muted">{t('sell.durationHint')}</p>
      </div>

      <SellFooter
        onBack={onBack}
        onSaveDraft={handleSubmit(onSaveDraft)}
        draftDisabled={!isValid}
        primaryLabel={t('sell.continue')}
        primaryDisabled={!isValid}
        busy={busy}
        status={status}
        error={error}
      />
    </form>
  )
}

// converted is the other side of the price: ≈ lei for a euro price, ≈ € for the others.
function converted(money: { amountMinor: number; currency: Currency }, rates: Rates): string {
  const { eur, mdl } = formatPrice(money, rates)
  return money.currency === 'EUR' ? mdl : `≈ ${eur}`
}
