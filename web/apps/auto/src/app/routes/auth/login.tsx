import { useNavigate, useSearchParams } from 'react-router'
import { AuthLayout } from '@/features/auth/components/auth-layout'
import { LoginForm } from '@/features/auth/components/login-form'
import { safeRedirect } from '@/features/auth/utils/redirect'
import { t } from '@/lib/i18n'

// After logging in, go back to the page RequireAuth sent the user away from.
export function LoginRoute() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const redirectTo = safeRedirect(searchParams.get('redirectTo'))

  return (
    <AuthLayout prompt={t('login.noAccount')} linkLabel={t('login.signUp')} linkTo="/register">
      <LoginForm onSuccess={() => navigate(redirectTo, { replace: true })} />
    </AuthLayout>
  )
}
