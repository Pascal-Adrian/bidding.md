import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Button } from '@bidding/ui/components/button'
import { Label } from '@bidding/ui/components/label'
import { PasswordInput } from '@bidding/ui/components/password-input'
import { useRequestPasswordResetMutation, useResetPasswordMutation } from '@/features/auth/api/auth-api'
import { CodeInput } from '@/features/auth/components/code-input'
import { FormError } from '@/features/auth/components/form-error'
import { FormHeader } from '@/features/auth/components/form-header'
import { useCountdown } from '@/features/auth/hooks/use-countdown'
import { apiErrorCode } from '@/features/auth/utils/api-error'
import { errorMessage } from '@/features/auth/utils/error-message'
import { codeSchema, newPasswordSchema } from '@/features/auth/utils/schemas'
import { t } from '@/lib/i18n'

// Same rules as ResetPasswordRequest.Validate (the email comes from step 1).
const resetSchema = z.object({ code: codeSchema, password: newPasswordSchema })

type ResetValues = z.infer<typeof resetSchema>

type ResetPasswordFormProps = {
  email: string
  onReset: () => void
  onChangeEmail: () => void
  resendAfter?: number // seconds before "Resend code" is enabled
}

// Step 2 of the reset: the emailed code and the new password, on one screen.
export function ResetPasswordForm({ email, onReset, onChangeEmail, resendAfter = 60 }: ResetPasswordFormProps) {
  const [resetPassword] = useResetPasswordMutation()
  const [requestReset] = useRequestPasswordResetMutation()
  const countdown = useCountdown(resendAfter)
  const {
    register,
    handleSubmit,
    setError,
    clearErrors,
    formState: { errors, isSubmitting },
  } = useForm<ResetValues>({
    resolver: zodResolver(resetSchema),
    defaultValues: { code: '', password: '' },
  })

  async function onSubmit({ code, password }: ResetValues) {
    try {
      await resetPassword({ email, code, password }).unwrap()
      onReset()
    } catch (error) {
      setError('root.server', { message: serverMessage(error) })
    }
  }

  async function onResend() {
    clearErrors()
    try {
      await requestReset({ email }).unwrap()
      countdown.restart()
    } catch (error) {
      setError('root.server', { message: serverMessage(error) })
    }
  }

  const minutes = Math.floor(countdown.remaining / 60)
  const seconds = String(countdown.remaining % 60).padStart(2, '0')

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-4">
      <FormHeader
        title={t('reset.new.title')}
        subtitle={
          <>
            {t('reset.new.subtitle')} <strong className="font-semibold text-ink">{email}</strong>.
          </>
        }
      />
      <FormError message={errors.code?.message ?? errors.password?.message ?? errors.root?.server?.message} />

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="reset-code">{t('reset.new.code')}</Label>
        <CodeInput
          id="reset-code"
          aria-invalid={errors.code || errors.root?.server ? true : undefined}
          {...register('code')}
        />
      </div>

      <div className="flex items-center justify-between gap-2 text-sm text-muted">
        {countdown.remaining > 0 ? (
          <span>
            {t('code.resendIn')}{' '}
            <span className="font-mono">
              {minutes}:{seconds}
            </span>
          </span>
        ) : (
          <button type="button" onClick={onResend} className="h-11 cursor-pointer font-semibold text-accent">
            {t('code.resend')}
          </button>
        )}
        <button type="button" onClick={onChangeEmail} className="h-11 cursor-pointer font-semibold text-accent">
          {t('reset.otherEmail')}
        </button>
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="reset-password">{t('reset.new.password')}</Label>
        <PasswordInput
          id="reset-password"
          autoComplete="new-password"
          showLabel={t('auth.showPassword')}
          hideLabel={t('auth.hidePassword')}
          aria-describedby="reset-password-hint"
          aria-invalid={errors.password ? true : undefined}
          {...register('password')}
        />
        <p id="reset-password-hint" className="text-[13px] text-muted">
          {t('reset.new.passwordHint')}
        </p>
      </div>

      <Button type="submit" size="form" disabled={isSubmitting}>
        {isSubmitting ? t('reset.new.submitting') : t('reset.new.submit')}
      </Button>
    </form>
  )
}

function serverMessage(error: unknown): string {
  return errorMessage(apiErrorCode(error), {
    invalid_code: 'code.error.invalid',
    validation_failed: 'reset.error.invalid',
  })
}
