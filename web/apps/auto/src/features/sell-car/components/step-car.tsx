import { useEffect, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { NativeSelect } from '@bidding/ui/components/native-select'
import { Textarea } from '@bidding/ui/components/textarea'
import { CHISINAU_SECTORS, REGIONS } from '@/config/regions'
import { useDecodeVinMutation } from '@/features/sell-car/api/sell-api'
import { Field } from '@/features/sell-car/components/field'
import { fieldHelpId } from '@/features/sell-car/utils/steps'
import { SellFooter } from '@/features/sell-car/components/sell-footer'
import type { DecodedVin } from '@/features/sell-car/types/listing'
import { apiCode } from '@/features/sell-car/utils/api-error'
import {
  BODIES,
  carSchema,
  COLORS,
  DRIVETRAINS,
  FUELS,
  GEARBOXES,
  STEERINGS,
  type CarValues,
} from '@/features/sell-car/utils/form'
import { t, type MessageKey } from '@/lib/i18n'
import type { StepNav } from '@/features/sell-car/components/step-nav'

type StepCarProps = StepNav<CarValues> & { now: Date }

type TextField = 'make' | 'model' | 'year' | 'mileageKm' | 'engineCc' | 'powerHp'
type SelectField = 'fuel' | 'gearbox' | 'drivetrain' | 'body' | 'color' | 'steering'

const vinErrors: Record<string, MessageKey> = {
  vin_not_found: 'sell.vin.notFound',
  vin_decoder_failed: 'sell.vin.unavailable',
  validation_failed: 'sell.error.vin',
  rate_limited: 'sell.vin.rateLimited',
}

// StepCar is step 1, About the car: VIN + Autofill, the car fields (1 column on phone, 2 from
// tablet), Highlights and the description.
export function StepCar({ defaultValues, onValues, now, onSaveDraft, canSaveDraft, onContinue, busy, status, error }: StepCarProps) {
  const {
    register,
    handleSubmit,
    setValue,
    subscribe,
    getValues,
    control,
    formState: { errors, isValid },
  } = useForm<CarValues>({ resolver: zodResolver(carSchema(now)), defaultValues, mode: 'onChange' })
  const [decodeVin, { isLoading: decoding }] = useDecodeVinMutation()
  const [vinMessage, setVinMessage] = useState<{ text: string; ok: boolean }>()

  // Every change goes up to the page, for the preview and so Back keeps what was typed.
  useEffect(() => subscribe({ formState: { values: true }, callback: ({ values }) => onValues(values) }), [subscribe, onValues])

  // Region and fuel change which sector and engine inputs are shown.
  const region = useWatch({ control, name: 'region' })
  const fuel = useWatch({ control, name: 'fuel' })

  async function autofill() {
    setVinMessage(undefined)
    try {
      const decoded = await decodeVin(getValues('vin')).unwrap()
      const filled = applyDecoded(decoded, (name, value) => setValue(name, value, { shouldValidate: true, shouldDirty: true }))
      setValue('vin', decoded.vin, { shouldValidate: true })
      setVinMessage({ text: t('sell.autofilled', { count: filled }), ok: true })
    } catch (e) {
      setVinMessage({ text: t(vinErrors[apiCode(e) ?? ''] ?? 'sell.vin.unavailable'), ok: false })
    }
  }

  const input = (name: TextField, numeric = false) => (
    <Input
      id={`sell-${name}`}
      inputMode={numeric ? 'numeric' : undefined}
      aria-invalid={errors[name] ? true : undefined}
      aria-describedby={errors[name] ? fieldHelpId(`sell-${name}`) : undefined}
      {...register(name)}
    />
  )
  const select = (name: SelectField, values: readonly string[], prefix: string) => (
    <NativeSelect
      id={`sell-${name}`}
      aria-invalid={errors[name] ? true : undefined}
      aria-describedby={errors[name] ? fieldHelpId(`sell-${name}`) : undefined}
      {...register(name)}
    >
      {name !== 'steering' && <option value="">{t('sell.choose')}</option>}
      {values.map((v) => (
        <option key={v} value={v}>
          {t(`${prefix}.${v}` as MessageKey)}
        </option>
      ))}
    </NativeSelect>
  )

  return (
    <form onSubmit={handleSubmit(onContinue)} noValidate className="flex flex-col gap-4.5">
      <div>
        <h2 className="text-xl font-extrabold">{t('sell.car.title')}</h2>
        <p className="mt-1 text-sm text-ink-2">{t('sell.car.subtitle')}</p>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="sell-vin">{t('sell.vinLabel')}</Label>
        <div className="flex gap-2">
          <Input
            id="sell-vin"
            autoComplete="off"
            spellCheck={false}
            placeholder={t('sell.vinPlaceholder')}
            className="font-mono text-[15px] uppercase"
            aria-invalid={errors.vin ? true : undefined}
            aria-describedby="sell-vin-help"
            {...register('vin')}
          />
          <Button type="button" variant="secondary" className="h-12.5 flex-none bg-ink px-4 text-white hover:bg-ink/90" onClick={autofill} disabled={decoding}>
            {t('sell.autofill')}
          </Button>
        </div>
        <p id="sell-vin-help" aria-live="polite" className="text-sm empty:hidden">
          {errors.vin ? (
            <span className="font-semibold text-error">{errors.vin.message}</span>
          ) : (
            vinMessage && <span className={vinMessage.ok ? 'font-semibold text-accent' : 'text-ink-2'}>{vinMessage.text}</span>
          )}
        </p>
      </div>

      <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
        <Field id="sell-make" label={t('sell.field.make')} error={errors.make?.message}>
          {input('make')}
        </Field>
        <Field id="sell-model" label={t('sell.field.model')} error={errors.model?.message}>
          {input('model')}
        </Field>
        <Field id="sell-year" label={t('sell.field.year')} error={errors.year?.message}>
          {input('year', true)}
        </Field>
        <Field id="sell-mileageKm" label={t('sell.field.mileage')} error={errors.mileageKm?.message}>
          {input('mileageKm', true)}
        </Field>
        <Field id="sell-fuel" label={t('sell.field.fuel')} error={errors.fuel?.message}>
          {select('fuel', FUELS, 'vehicle.fuel')}
        </Field>
        <Field id="sell-gearbox" label={t('sell.field.gearbox')} error={errors.gearbox?.message}>
          {select('gearbox', GEARBOXES, 'vehicle.gearbox')}
        </Field>
        <Field id="sell-drivetrain" label={t('sell.field.drivetrain')} error={errors.drivetrain?.message}>
          {select('drivetrain', DRIVETRAINS, 'vehicle.drivetrain')}
        </Field>
        <Field id="sell-body" label={t('sell.field.body')} error={errors.body?.message}>
          {select('body', BODIES, 'vehicle.body')}
        </Field>
        <Field
          id="sell-engineCc"
          label={t('sell.field.engine')}
          error={errors.engineCc?.message}
          hint={fuel === 'electric' ? t('sell.engineElectricHint') : undefined}
        >
          {input('engineCc', true)}
        </Field>
        <Field id="sell-powerHp" label={t('sell.field.power')} error={errors.powerHp?.message}>
          {input('powerHp', true)}
        </Field>
        <Field id="sell-color" label={t('sell.field.color')} error={errors.color?.message}>
          {select('color', COLORS, 'vehicle.color')}
        </Field>
        <Field id="sell-steering" label={t('sell.field.steering')} error={errors.steering?.message}>
          {select('steering', STEERINGS, 'vehicle.steering')}
        </Field>
        <Field id="sell-region" label={t('sell.field.region')} error={errors.region?.message}>
          <NativeSelect
            id="sell-region"
            aria-invalid={errors.region ? true : undefined}
            {...register('region', { onChange: () => setValue('sector', '', { shouldValidate: true }) })}
          >
            <option value="">{t('sell.choose')}</option>
            {REGIONS.map((r) => (
              <option key={r.slug} value={r.slug}>
                {r.name}
              </option>
            ))}
          </NativeSelect>
        </Field>
        {region === 'chisinau' ? (
          <Field id="sell-sector" label={t('sell.field.sector')} error={errors.sector?.message}>
            <NativeSelect id="sell-sector" aria-invalid={errors.sector ? true : undefined} {...register('sector')}>
              <option value="">{t('sell.choose')}</option>
              {CHISINAU_SECTORS.map((s) => (
                <option key={s.slug} value={s.slug}>
                  {s.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
        ) : (
          <Field id="sell-sector" label={t('sell.field.locality')} error={errors.sector?.message}>
            <Input id="sell-sector" aria-invalid={errors.sector ? true : undefined} {...register('sector')} />
          </Field>
        )}
        <Field
          id="sell-highlights"
          label={t('sell.highlights')}
          error={errors.highlights?.message}
          hint={t('sell.highlightsHint')}
          className="md:col-span-2"
        >
          <Input
            id="sell-highlights"
            placeholder={t('sell.highlightsPlaceholder')}
            aria-invalid={errors.highlights ? true : undefined}
            aria-describedby={fieldHelpId('sell-highlights')}
            {...register('highlights')}
          />
        </Field>
      </div>

      <Field id="sell-description" label={t('sell.description')}>
        <Textarea id="sell-description" rows={5} placeholder={t('sell.descriptionPlaceholder')} {...register('description')} />
      </Field>

      <SellFooter
        onSaveDraft={canSaveDraft ? handleSubmit(onSaveDraft) : undefined}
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

// applyDecoded copies what the decoder knew into the form (as text) and returns how many fields
// it filled.
function applyDecoded(d: DecodedVin, set: (name: keyof CarValues, value: string) => void): number {
  let n = 0
  for (const name of d.filled) {
    const value = d[name as keyof DecodedVin]
    if (value === undefined || name === 'vin' || name === 'filled') continue
    set(name as keyof CarValues, String(value))
    n++
  }
  return n
}
