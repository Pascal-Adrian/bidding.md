import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { useSendPhoneCodeMutation } from '@/features/auth/api/auth-api'
import { FormError } from '@/features/auth/components/form-error'
import { FormHeader } from '@/features/auth/components/form-header'
import { apiErrorCode } from '@/features/auth/utils/api-error'
import { errorMessage } from '@/features/auth/utils/error-message'
import { t } from '@/lib/i18n'

// The +373 prefix is fixed in the UI, so the field holds the national number.
// Same rule as normalizePhone in backend/internal/user/requests.go: spaces,
// dashes, dots and parentheses are ignored, a leading 0 is dropped, and what is
// left must be 8 digits starting with 6 or 7 (a Moldovan mobile number).
const phoneSchema = z.object({
  phone: z
    .string()
    .transform((s) => s.replace(/[\s\-.()]/g, '').replace(/^0(?=\d{8}$)/, ''))
    .pipe(z.string().regex(/^[67]\d{7}$/, t('phone.error.format')))
    .transform((national) => `+373${national}`),
})

type PhoneFormInput = z.input<typeof phoneSchema>
type PhoneFormOutput = z.output<typeof phoneSchema>

type PhoneFormProps = {
  eyebrow?: string
  defaultPhone?: string // national part, when coming back via "Change number"
  onSent: (phone: string) => void // phone in E.164, e.g. +37369123456
}

export function PhoneForm({ eyebrow, defaultPhone = '', onSent }: PhoneFormProps) {
  const [sendCode, { error: serverError, isLoading }] = useSendPhoneCodeMutation()
  const {
    register,
    handleSubmit,
    formState: { errors },
  } = useForm<PhoneFormInput, unknown, PhoneFormOutput>({
    resolver: zodResolver(phoneSchema),
    defaultValues: { phone: defaultPhone },
  })

  async function onSubmit({ phone }: PhoneFormOutput) {
    try {
      await sendCode({ phone }).unwrap()
      onSent(phone)
    } catch {
      // shown from serverError below
    }
  }

  const message =
    errors.phone?.message ??
    (serverError &&
      errorMessage(apiErrorCode(serverError), {
        phone_taken: 'phone.error.taken',
        validation_failed: 'phone.error.format',
        already_verified: 'phone.error.alreadyVerified',
      }))

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-4.5">
      <FormHeader eyebrow={eyebrow} title={t('phone.title')} subtitle={t('phone.subtitle')} />
      <FormError message={message} />

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="phone">{t('phone.label')}</Label>
        <div className="flex">
          <span className="flex h-12.5 flex-none items-center rounded-l-xl border border-r-0 border-line-strong bg-surface px-3 font-semibold">
            +373
          </span>
          <Input
            id="phone"
            type="tel"
            inputMode="tel"
            autoComplete="tel-national"
            placeholder={t('phone.placeholder')}
            className="rounded-l-none"
            aria-invalid={errors.phone ? true : undefined}
            {...register('phone')}
          />
        </div>
      </div>

      <Button type="submit" size="form" disabled={isLoading}>
        {isLoading ? t('phone.submitting') : t('phone.submit')}
      </Button>
    </form>
  )
}
