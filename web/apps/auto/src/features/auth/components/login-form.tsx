import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from 'react-router'
import { z } from 'zod'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { PasswordInput } from '@bidding/ui/components/password-input'
import { useLoginMutation } from '@/features/auth/api/auth-api'
import { apiErrorCode } from '@/features/auth/utils/api-error'
import { t } from '@/lib/i18n'

// Same rules as LoginRequest.Validate in backend/internal/user/requests.go: an
// email and a password are required, the password is at most 128 characters.
// Format and length rules for new passwords belong to register, not login.
const loginSchema = z.object({
  email: z.string().trim().min(1, t('auth.error.emailRequired')),
  password: z.string().min(1, t('auth.error.passwordRequired')).max(128, t('auth.error.passwordTooLong')),
})

type LoginValues = z.infer<typeof loginSchema>

type LoginFormProps = {
  onSuccess: () => void
}

export function LoginForm({ onSuccess }: LoginFormProps) {
  const [login, { error: serverError, isLoading }] = useLoginMutation()
  const {
    register,
    handleSubmit,
    formState: { errors },
  } = useForm<LoginValues>({
    resolver: zodResolver(loginSchema),
    defaultValues: { email: '', password: '' },
  })

  async function onSubmit(values: LoginValues) {
    try {
      await login(values).unwrap()
      onSuccess()
    } catch {
      // The error is shown from the mutation state (serverError) below.
    }
  }

  // docs/design.md §4 Forms: one error line above the fields.
  const errorMessage =
    errors.email?.message ?? errors.password?.message ?? (serverError && serverErrorMessage(apiErrorCode(serverError)))

  return (
    <form onSubmit={handleSubmit(onSubmit)} noValidate className="flex flex-col gap-4.5">
      <div>
        <h1 className="text-3xl leading-[1.1] font-extrabold tracking-[-0.03em]">{t('login.title')}</h1>
        <p className="mt-2 text-ink-2">{t('login.subtitle')}</p>
      </div>

      {errorMessage && (
        <p role="alert" className="text-sm font-semibold text-error">
          {errorMessage}
        </p>
      )}

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="login-email">{t('auth.email')}</Label>
        <Input
          id="login-email"
          type="email"
          autoComplete="email"
          aria-invalid={errors.email ? true : undefined}
          {...register('email')}
        />
      </div>

      <div className="flex flex-col gap-1.5">
        <Label htmlFor="login-password">{t('auth.password')}</Label>
        <PasswordInput
          id="login-password"
          autoComplete="current-password"
          showLabel={t('auth.showPassword')}
          hideLabel={t('auth.hidePassword')}
          aria-invalid={errors.password ? true : undefined}
          {...register('password')}
        />
      </div>

      <Link to="/reset-password" className="flex min-h-11 items-center self-end text-sm font-semibold text-accent">
        {t('login.forgotPassword')}
      </Link>

      <Button type="submit" size="form" disabled={isLoading}>
        {isLoading ? t('login.submitting') : t('login.submit')}
      </Button>

      <p className="text-center text-ink-2">
        {t('login.noAccount')}{' '}
        <Link to="/register" className="font-bold text-accent">
          {t('login.createOne')}
        </Link>
      </p>
    </form>
  )
}

function serverErrorMessage(code: ReturnType<typeof apiErrorCode>): string {
  switch (code) {
    case 'invalid_credentials':
      return t('login.error.invalidCredentials')
    case 'rate_limited':
      return t('auth.error.rateLimited')
    default:
      return t('auth.error.generic')
  }
}
