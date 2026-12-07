import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from 'react-router'
import { z } from 'zod'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { useRequestPasswordResetMutation } from '@/features/auth/api/auth-api'
import { FormError } from '@/features/auth/components/form-error'
import { FormHeader } from '@/features/auth/components/form-header'
import { apiErrorCode } from '@/features/auth/utils/api-error'
import { errorMessage } from '@/features/auth/utils/error-message'
import { emailSchema } from '@/features/auth/utils/schemas'
import { t } from '@/lib/i18n'

const requestSchema = z.object({ email: emailSchema })

type RequestValues = z.infer<typeof requestSchema>

type ResetRequestFormProps = {
  defaultEmail?: string // when coming back via "Use another email"
  onSent: (email: string) => void
}

// Step 1 of the reset: the account email. The API answers 204 for any email, so the next
// step never says whether an account exists.
export function ResetRequestForm({ defaultEmail = '', onSent }: ResetRequestFormProps) {
  const [requestReset, { error: serverError, isLoading }] = useRequestPasswordResetMutation()
  const {
    register,
    handleSubmit,
    formState: { errors },
  } = useForm<RequestValues>({
    resolver: zodResolver(requestSchema),
    defaultValues: { email: defaultEmail },
  })

  async function onSubmit({ email }: RequestValues) {
    try {
      await requestReset({ email }).unwrap()
      onSent(email)
    } catch {
      // shown from serverError below
    }
  }

  const message = errors.email?.message ?? (serverError && errorMessage(apiErrorCode(serverError)))

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-4.5">
      <FormHeader title={t('reset.request.title')} subtitle={t('reset.request.subtitle')} />
      <FormError message={message} />

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="reset-email">{t('auth.email')}</Label>
        <Input
          id="reset-email"
          type="email"
          autoComplete="email"
          aria-invalid={errors.email ? true : undefined}
          {...register('email')}
        />
      </div>

      <Button type="submit" size="form" disabled={isLoading}>
        {isLoading ? t('reset.request.submitting') : t('reset.request.submit')}
      </Button>

      <Link to="/login" className="flex min-h-11 items-center justify-center font-semibold text-accent">
        {t('reset.backToLogin')}
      </Link>
    </form>
  )
}
