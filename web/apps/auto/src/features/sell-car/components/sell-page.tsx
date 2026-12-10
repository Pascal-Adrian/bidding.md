import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { skipToken } from '@reduxjs/toolkit/query'
import { ArrowLeft } from 'lucide-react'
import {
  useCreateListingMutation,
  useGetListingQuery,
  useSubmitListingMutation,
  useUpdateListingMutation,
} from '@/features/sell-car/api/sell-api'
import { SellDone } from '@/features/sell-car/components/sell-done'
import { SellPreview } from '@/features/sell-car/components/sell-preview'
import { SellProgress } from '@/features/sell-car/components/sell-progress'
import { StepCar } from '@/features/sell-car/components/step-car'
import { StepPhotos } from '@/features/sell-car/components/step-photos'
import { StepPrice } from '@/features/sell-car/components/step-price'
import { StepReview } from '@/features/sell-car/components/step-review'
import type { CarListing } from '@/features/sell-car/types/listing'
import { apiCode, apiFields } from '@/features/sell-car/utils/api-error'
import { MIN_PHOTOS, type StepIndex } from '@/features/sell-car/utils/steps'
import { emptyCar, emptyPrice, fromListing, toRequest, type CarValues, type PriceValues } from '@/features/sell-car/utils/form'
import { useGetRatesQuery } from '@/lib/rates-api'
import { t, type MessageKey } from '@/lib/i18n'

// SellPage is "Sell your car" (docs/design.md, Sell screens) for a new listing (/sell) or a
// saved draft or rejected listing (/sell/<id>). It loads the listing, then hands it to the form.
export function SellPage({ listingId }: { listingId?: string }) {
  const { data, error, isLoading } = useGetListingQuery(listingId ?? skipToken)
  // Set by a successful submit. It lives here, not in SellForm: the submit refetches the
  // listing, now pending_review, and the guard below then replaces the form.
  const [submitted, setSubmitted] = useState(false)

  let blocked: MessageKey | undefined
  if (listingId && isLoading) blocked = 'sell.loading'
  else if (listingId && error) blocked = apiCode(error) === 'not_found' ? 'sell.notFound' : 'sell.loadError'
  else if (data && data.status !== 'draft' && data.status !== 'rejected') blocked = 'sell.inReview'

  return (
    <div className="mx-auto max-w-320 px-4 pt-3 pb-32 md:px-8 md:pt-6 md:pb-14 lg:pt-8">
        <Link to="/" aria-label={t('sell.backToAuctions')} className="-ml-3 flex size-11 items-center justify-center md:hidden">
          <ArrowLeft className="size-5.5" aria-hidden />
        </Link>
        <h1 className="text-[28px] leading-tight font-extrabold tracking-[-0.03em]">{t('sell.title')}</h1>
        {submitted ? (
          <div className="mt-6">
            <SellDone />
          </div>
        ) : blocked ? (
          <p role={blocked === 'sell.loading' ? 'status' : 'alert'} className="mt-6 text-ink-2">
            {t(blocked)}
          </p>
        ) : (
          // The same element before and after the first save (/sell → /sell/<id>), so the form
          // keeps its step and values when the URL changes.
          <SellForm initial={data} onSubmitted={() => setSubmitted(true)} />
        )}
    </div>
  )
}

const fieldLabels: Record<string, MessageKey> = {
  vin: 'sell.vin',
  make: 'sell.field.make',
  model: 'sell.field.model',
  year: 'sell.field.year',
  mileageKm: 'sell.field.mileage',
  fuel: 'sell.field.fuel',
  gearbox: 'sell.field.gearbox',
  drivetrain: 'sell.field.drivetrain',
  body: 'sell.field.body',
  engineCc: 'sell.field.engine',
  powerHp: 'sell.field.power',
  color: 'sell.field.color',
  steering: 'sell.field.steering',
  region: 'sell.field.region',
  sector: 'sell.field.sector',
  highlights: 'sell.highlights',
  description: 'sell.description',
  currency: 'sell.currency',
  startPrice: 'sell.startPrice',
  reservePrice: 'sell.reservePrice',
  startsAt: 'sell.durationLabel',
  endsAt: 'sell.durationLabel',
  photos: 'sell.step.photos',
}

// errorText turns a refused save or submit into one line.
function errorText(error: unknown): string {
  switch (apiCode(error)) {
    case 'validation_failed': {
      const names = Object.keys(apiFields(error)).map((f) => t(fieldLabels[f] ?? 'sell.error.someField'))
      return t('sell.error.invalid', { fields: [...new Set(names)].join(', ') })
    }
    case 'not_editable':
      return t('sell.error.notEditable')
    case 'verification_required':
      return t('sell.error.verification')
    default:
      return t('sell.error.generic')
  }
}

function firstStep(l: CarListing | undefined): StepIndex {
  if (!l || l.status === 'rejected') return 0 // a rejected listing is usually fixed in its details
  return l.photos.length >= MIN_PHOTOS ? 3 : 2
}

// SellForm runs the four steps. Each step is its own react-hook-form + zod form; this keeps the
// values between steps and does the saving. A draft is stored from the price step on (the API
// needs a price), photos upload to it as they are picked, and every later Continue saves again.
function SellForm({ initial, onSubmitted }: { initial?: CarListing; onSubmitted: () => void }) {
  const navigate = useNavigate()
  const [now] = useState(() => new Date())
  const [step, setStep] = useState<StepIndex>(() => firstStep(initial))
  const [values, setValues] = useState(() => (initial ? fromListing(initial) : { car: emptyCar, price: emptyPrice }))
  const [id, setId] = useState(initial?.id)
  const [busy, setBusy] = useState(false)
  const [status, setStatus] = useState<string>()
  const [error, setError] = useState<string>()

  const { data: listing } = useGetListingQuery(id ?? skipToken)
  const { data: rates } = useGetRatesQuery()
  const [createListing] = useCreateListingMutation()
  const [updateListing] = useUpdateListingMutation()
  const [submitListing] = useSubmitListingMutation()

  const photos = listing?.photos ?? []
  const setCar = (car: CarValues) => setValues((v) => ({ ...v, car }))
  const setPrice = (price: PriceValues) => setValues((v) => ({ ...v, price }))

  function go(to: StepIndex) {
    setStatus(undefined)
    setError(undefined)
    setStep(to)
    window.scrollTo({ top: 0 })
  }

  // save stores the whole listing: POST the first time (then the URL becomes /sell/<id>), PUT after.
  async function save(car: CarValues, price: PriceValues): Promise<boolean> {
    setBusy(true)
    setStatus(undefined)
    setError(undefined)
    try {
      const body = toRequest(car, price, new Date())
      if (id) {
        await updateListing({ id, body }).unwrap()
      } else {
        const created = await createListing(body).unwrap()
        setId(created.id)
        void navigate(`/sell/${created.id}`, { replace: true })
      }
      return true
    } catch (e) {
      setError(errorText(e))
      return false
    } finally {
      setBusy(false)
    }
  }

  async function saveDraft(car: CarValues, price: PriceValues) {
    if (await save(car, price)) setStatus(t('sell.draftSaved'))
  }

  async function submit() {
    if (!id) return
    setBusy(true)
    setError(undefined)
    try {
      await submitListing(id).unwrap()
      onSubmitted()
      window.scrollTo({ top: 0 })
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }

  const shared = { busy, status, error }
  return (
    <div className="flex items-start gap-16">
      <div className="min-w-0 flex-1 lg:max-w-180">
        {initial?.status === 'rejected' && initial.rejectionReason && (
          <p role="note" className="mt-4 rounded-xl bg-surface p-4 text-sm text-ink-2">
            <span className="font-bold text-ink">{t('sell.rejected')}</span> {initial.rejectionReason}
          </p>
        )}
        <div className="mt-4">
          <SellProgress step={step} />
        </div>
        <div className="mt-6">
          {step === 0 && (
            <StepCar
              {...shared}
              now={now}
              defaultValues={values.car}
              onValues={setCar}
              canSaveDraft={id !== undefined}
              onSaveDraft={(car) => saveDraft(car, values.price)}
              onContinue={async (car) => {
                setCar(car)
                if (!id || (await save(car, values.price))) go(1)
              }}
            />
          )}
          {step === 1 && (
            <StepPrice
              {...shared}
              rates={rates}
              defaultValues={values.price}
              onValues={setPrice}
              canSaveDraft
              onSaveDraft={(price) => saveDraft(values.car, price)}
              onContinue={async (price) => {
                setPrice(price)
                if (await save(values.car, price)) go(2)
              }}
              onBack={() => go(0)}
            />
          )}
          {step === 2 && id && (
            <StepPhotos
              listingId={id}
              photos={photos}
              status={status}
              onBack={() => go(1)}
              onSaveDraft={() => setStatus(t('sell.draftSaved'))}
              onContinue={() => go(3)}
            />
          )}
          {step === 3 && (
            <StepReview
              car={values.car}
              price={values.price}
              photoCount={photos.length}
              onEdit={go}
              onBack={() => go(2)}
              onSubmit={submit}
              busy={busy}
              error={error}
            />
          )}
        </div>
      </div>
      <SellPreview car={values.car} price={values.price} photoUrl={photos[0]?.url ?? null} rates={rates} now={now} />
    </div>
  )
}
