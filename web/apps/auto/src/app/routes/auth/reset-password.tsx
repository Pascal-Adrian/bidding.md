import { AuthLayout } from '@/features/auth/components/auth-layout'
import { ResetFlow } from '@/features/auth/components/reset-flow'
import { t } from '@/lib/i18n'

export function ResetPasswordRoute() {
  return (
    <AuthLayout
      prompt={t('reset.rememberedIt')}
      linkLabel={t('reset.logIn')}
      linkTo="/login"
      panelTitle={t('reset.panel.title')}
      panelPoints={[t('reset.panel.point1'), t('reset.panel.point2'), t('reset.panel.point3')]}
    >
      <ResetFlow />
    </AuthLayout>
  )
}
