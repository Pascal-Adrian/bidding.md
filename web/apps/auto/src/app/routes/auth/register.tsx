import { AuthLayout } from '@/features/auth/components/auth-layout'
import { RegisterFlow } from '@/features/auth/components/register-flow'
import { t } from '@/lib/i18n'

export function RegisterRoute() {
  return (
    <AuthLayout
      prompt={t('register.haveAccount')}
      linkLabel={t('register.logIn')}
      linkTo="/login"
      panelTitle={t('register.panel.title')}
      panelPoints={[t('register.panel.point1'), t('register.panel.point2'), t('register.panel.point3')]}
    >
      <RegisterFlow />
    </AuthLayout>
  )
}
