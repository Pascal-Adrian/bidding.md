import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from 'react-router'
import { z } from 'zod'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { PasswordInput } from '@bidding/ui/components/password-input'
import { useRegisterMutation } from '@/features/auth/api/auth-api'
import { FormError } from '@/features/auth/components/form-error'
import { FormHeader } from '@/features/auth/components/form-header'
import { apiErrorCode } from '@/features/auth/utils/api-error'
import { errorMessage } from '@/features/auth/utils/error-message'
import { t } from '@/lib/i18n'

// Same rules as RegisterRequest.Validate in backend/internal/user/requests.go:
// a plain email address of at most 254 characters, and a password of 12–128
// characters. The backend counts characters (runes), not UTF-16 units, so the
// length is checked on [...password] to count an emoji as one character.
const registerSchema = z.object({
  email: z
    .string()
    .trim()
    .min(1, t('auth.error.emailRequired'))
    .max(254, t('register.error.emailTooLong'))
    .pipe(z.email(t('register.error.emailInvalid'))),
  password: z
    .string()
    .refine((pw) => [...pw].length >= 12, t('register.error.passwordTooShort'))
    .refine((pw) => [...pw].length <= 128, t('auth.error.passwordTooLong')),
  // Checked only here: the API has no terms field yet.
  terms: z.boolean().refine((accepted) => accepted, t('register.error.termsRequired')),
})

type RegisterValues = z.infer<typeof registerSchema>

type RegisterFormProps = {
  eyebrow: string
  onRegistered: () => void
}

export function RegisterForm({ eyebrow, onRegistered }: RegisterFormProps) {
  const [registerUser, { error: serverError, isLoading }] = useRegisterMutation()
  const {
    register,
    handleSubmit,
    formState: { errors },
  } = useForm<RegisterValues>({
    resolver: zodResolver(registerSchema),
    defaultValues: { email: '', password: '', terms: false },
  })

  async function onSubmit({ email, password }: RegisterValues) {
    try {
      await registerUser({ email, password }).unwrap()
      onRegistered()
    } catch {
      // shown from serverError below
    }
  }

  const message =
    errors.email?.message ??
    errors.password?.message ??
    errors.terms?.message ??
    (serverError &&
      errorMessage(apiErrorCode(serverError), {
        email_taken: 'register.error.emailTaken',
        validation_failed: 'register.error.invalid',
      }))

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-4">
      <FormHeader eyebrow={eyebrow} title={t('register.title')} subtitle={t('register.subtitle')} />
      <FormError message={message} />

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="register-email">{t('auth.email')}</Label>
        <Input
          id="register-email"
          type="email"
          autoComplete="email"
          aria-invalid={errors.email ? true : undefined}
          {...register('email')}
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="register-password">{t('auth.password')}</Label>
        <PasswordInput
          id="register-password"
          autoComplete="new-password"
          showLabel={t('auth.showPassword')}
          hideLabel={t('auth.hidePassword')}
          aria-describedby="register-password-hint"
          aria-invalid={errors.password ? true : undefined}
          {...register('password')}
        />
        <p id="register-password-hint" className="text-[13px] text-muted">
          {t('register.passwordHint')}
        </p>
      </div>

      {/* docs/design.md §4 Forms: native 18 px checkbox, whole label clickable, ≥ 44 px row. */}
      <label className="flex min-h-11 cursor-pointer items-start gap-2.5 py-1 text-sm text-ink-2">
        <input
          type="checkbox"
          className="mt-px size-4.5 flex-none accent-accent"
          aria-invalid={errors.terms ? true : undefined}
          {...register('terms')}
        />
        <span>
          {t('register.termsBefore')}{' '}
          {/* New tab, so following the link does not lose what was typed. */}
          <Link to="/terms" target="_blank" rel="noopener" className="font-semibold text-accent">
            {t('register.terms')}
          </Link>{' '}
          {t('register.termsAnd')}{' '}
          <Link to="/privacy" target="_blank" rel="noopener" className="font-semibold text-accent">
            {t('register.privacy')}
          </Link>
          .
        </span>
      </label>

      <Button type="submit" size="form" disabled={isLoading}>
        {isLoading ? t('register.submitting') : t('register.submit')}
      </Button>

      <p className="text-center text-ink-2">
        {t('register.haveAccount')}{' '}
        <Link to="/login" className="font-bold text-accent">
          {t('register.logIn')}
        </Link>
      </p>
    </form>
  )
}
