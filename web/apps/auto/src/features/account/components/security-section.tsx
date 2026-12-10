import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Laptop, Smartphone, Tablet } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@bidding/ui/components/dialog'
import { Label } from '@bidding/ui/components/label'
import { PasswordInput } from '@bidding/ui/components/password-input'
import {
  useChangePasswordMutation,
  useGetSessionsQuery,
  useSignOutOthersMutation,
  useSignOutSessionMutation,
} from '@/features/account/api/account-api'
import type { DeviceSession } from '@/features/account/types/account'
import { apiError } from '@/features/account/utils/api-error'
import { passwordSchema, type PasswordValues } from '@/features/account/utils/schemas'
import { t } from '@/lib/i18n'
import { formatAgo } from '@/lib/timer'

// SecuritySection: change password (in a dialog), the signed-in devices with "Sign out" each,
// and "Sign out other devices".
export function SecuritySection() {
  const [passwordOpen, setPasswordOpen] = useState(false)
  const [changed, setChanged] = useState(false)

  return (
    <div className="divide-y divide-line">
      <div className="flex items-center justify-between gap-4 py-3">
        <div>
          <p className="font-semibold">{t('settings.password')}</p>
          {changed && (
            <p role="status" className="text-sm text-accent">
              {t('settings.passwordChanged')}
            </p>
          )}
        </div>
        <Button variant="outline" onClick={() => setPasswordOpen(true)}>
          {t('settings.changePassword')}
        </Button>
      </div>
      <Devices />

      <Dialog open={passwordOpen} onOpenChange={setPasswordOpen}>
        <DialogContent closeLabel={t('common.close')}>
          <DialogHeader>
            <DialogTitle>{t('settings.changePassword')}</DialogTitle>
          </DialogHeader>
          <PasswordForm
            onDone={() => {
              setPasswordOpen(false)
              setChanged(true)
            }}
          />
        </DialogContent>
      </Dialog>
    </div>
  )
}

function PasswordForm({ onDone }: { onDone: () => void }) {
  const [changePassword, { isLoading }] = useChangePasswordMutation()
  const [formError, setFormError] = useState<string | null>(null)
  const {
    register,
    handleSubmit,
    setError,
    formState: { errors },
  } = useForm<PasswordValues>({ resolver: zodResolver(passwordSchema), defaultValues: { currentPassword: '', newPassword: '' } })

  const onSubmit = async (values: PasswordValues) => {
    setFormError(null)
    try {
      await changePassword(values).unwrap()
      onDone()
    } catch (err) {
      const { code, fields } = apiError(err)
      if (code === 'wrong_password') {
        setError('currentPassword', { message: t('settings.error.wrongPassword') })
      } else if (code === 'rate_limited') {
        setFormError(t('settings.error.rateLimited'))
      } else if (fields.newPassword) {
        setError('newPassword', { message: fields.newPassword })
      } else {
        setFormError(t('settings.saveFailed'))
      }
    }
  }

  return (
    <form onSubmit={(e) => void handleSubmit(onSubmit)(e)} className="space-y-4" noValidate>
      {formError && (
        <p role="alert" className="text-sm font-semibold text-error">
          {formError}
        </p>
      )}
      <div className="space-y-1.5">
        <Label htmlFor="currentPassword">{t('settings.currentPassword')}</Label>
        <PasswordInput
          id="currentPassword"
          autoComplete="current-password"
          showLabel={t('auth.showPassword')}
          hideLabel={t('auth.hidePassword')}
          aria-invalid={Boolean(errors.currentPassword)}
          {...register('currentPassword')}
        />
        {errors.currentPassword && <p className="text-[13px] font-semibold text-error">{errors.currentPassword.message}</p>}
      </div>
      <div className="space-y-1.5">
        <Label htmlFor="newPassword">{t('settings.newPassword')}</Label>
        <PasswordInput
          id="newPassword"
          autoComplete="new-password"
          showLabel={t('auth.showPassword')}
          hideLabel={t('auth.hidePassword')}
          aria-invalid={Boolean(errors.newPassword)}
          {...register('newPassword')}
        />
        {errors.newPassword && <p className="text-[13px] font-semibold text-error">{errors.newPassword.message}</p>}
        <p className="text-[13px] text-muted">{t('settings.passwordNote')}</p>
      </div>
      <Button type="submit" size="form" disabled={isLoading}>
        {t('settings.changePassword')}
      </Button>
    </form>
  )
}

const kindIcons = { mobile: Smartphone, tablet: Tablet, desktop: Laptop, '': Laptop }

function Devices() {
  const { data: sessions, isLoading } = useGetSessionsQuery()
  const [signOut] = useSignOutSessionMutation()
  const [signOutOthers, others] = useSignOutOthersMutation()
  const now = new Date()
  const hasOthers = (sessions ?? []).some((s) => !s.current)

  return (
    <div className="py-3">
      <p className="font-semibold">{t('settings.devices')}</p>
      {isLoading && <p className="text-sm text-muted">{t('settings.loading')}</p>}
      <ul className="divide-y divide-line">
        {(sessions ?? []).map((s) => (
          <DeviceRow key={s.id} session={s} now={now} onSignOut={() => void signOut(s.id)} />
        ))}
      </ul>
      <Button variant="outline" className="mt-2" disabled={!hasOthers || others.isLoading} onClick={() => void signOutOthers()}>
        {t('settings.signOutOthers')}
      </Button>
    </div>
  )
}

function DeviceRow({ session: s, now, onSignOut }: { session: DeviceSession; now: Date; onSignOut: () => void }) {
  const Icon = kindIcons[s.kind]
  const name = [s.browser, s.os].filter(Boolean).join(' · ') || t('settings.unknownDevice')
  return (
    <li className="flex items-center gap-3 py-3">
      <Icon className="size-5 flex-none text-ink-2" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="truncate text-[15px] font-semibold">{name}</p>
        <p className="text-[13px] text-muted">
          {s.current ? t('settings.thisDevice') : t('settings.lastActive', { ago: formatAgo(new Date(s.lastSeenAt), now) })}
          {s.ip && ` · ${s.ip}`}
        </p>
      </div>
      {!s.current && (
        <Button variant="ghost" className="text-ink-2" onClick={onSignOut} aria-label={t('settings.signOutDevice', { name })}>
          {t('settings.signOut')}
        </Button>
      )}
    </li>
  )
}
