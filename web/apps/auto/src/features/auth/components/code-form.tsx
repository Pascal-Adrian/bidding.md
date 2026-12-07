import type { ReactNode } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Button } from '@bidding/ui/components/button'
import { Label } from '@bidding/ui/components/label'
import { CodeInput } from '@/features/auth/components/code-input'
import { FormError } from '@/features/auth/components/form-error'
import { FormHeader } from '@/features/auth/components/form-header'
import { useCountdown } from '@/features/auth/hooks/use-countdown'
import { apiErrorCode } from '@/features/auth/utils/api-error'
import { errorMessage } from '@/features/auth/utils/error-message'
import { codeSchema as code } from '@/features/auth/utils/schemas'
import { t } from '@/lib/i18n'

const codeFormSchema = z.object({ code })

type CodeValues = z.infer<typeof codeFormSchema>

type CodeFormProps = {
  eyebrow?: string
  title: string
  subtitle: ReactNode
  label: string
  // verify and resend come from the caller (phone or email endpoints) and must
  // reject with the RTK Query error on failure, e.g. mutation(...).unwrap().
  verify: (code: string) => Promise<unknown>
  resend: () => Promise<unknown>
  onVerified: () => void
  resendAfter?: number // seconds before "Resend" is enabled
  secondaryAction?: ReactNode // e.g. "Change number"
  footnote?: string
}

// CodeForm is the 6-digit code step used for both the SMS and the email code
// (docs/design.md §4 Forms: one numeric input, JetBrains Mono 30/700, centred).
export function CodeForm({
  eyebrow,
  title,
  subtitle,
  label,
  verify,
  resend,
  onVerified,
  resendAfter = 60,
  secondaryAction,
  footnote,
}: CodeFormProps) {
  const countdown = useCountdown(resendAfter)
  const {
    register,
    handleSubmit,
    setError,
    clearErrors,
    formState: { errors, isSubmitting },
  } = useForm<CodeValues>({
    resolver: zodResolver(codeFormSchema),
    defaultValues: { code: '' },
  })

  async function onSubmit({ code }: CodeValues) {
    try {
      await verify(code)
      onVerified()
    } catch (error) {
      setError('root.server', { message: serverMessage(error) })
    }
  }

  async function onResend() {
    clearErrors()
    try {
      await resend()
      countdown.restart()
    } catch (error) {
      setError('root.server', { message: serverMessage(error) })
    }
  }

  const minutes = Math.floor(countdown.remaining / 60)
  const seconds = String(countdown.remaining % 60).padStart(2, '0')

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-4">
      <FormHeader eyebrow={eyebrow} title={title} subtitle={subtitle} />
      <FormError message={errors.code?.message ?? errors.root?.server?.message} />

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="code">{label}</Label>
        <CodeInput
          id="code"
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
        {secondaryAction}
      </div>

      <Button type="submit" size="form" disabled={isSubmitting}>
        {isSubmitting ? t('code.submitting') : t('code.submit')}
      </Button>

      {footnote && <p className="text-[13px] text-muted">{footnote}</p>}
    </form>
  )
}

function serverMessage(error: unknown): string {
  return errorMessage(apiErrorCode(error), {
    invalid_code: 'code.error.invalid',
    validation_failed: 'code.error.format',
  })
}
