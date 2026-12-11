import { useRef, useState, type ChangeEvent } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { useRemoveAvatarMutation, useSetAvatarMutation, useUpdateProfileMutation } from '@/features/account/api/account-api'
import type { Account } from '@/features/account/types/account'
import { apiError } from '@/features/account/utils/api-error'
import { initialsOf } from '@/features/account/utils/initials'
import { profileSchema, type ProfileValues } from '@/features/account/utils/schemas'
import { t } from '@/lib/i18n'

const memberSince = new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric' })

// ProfileRow (docs/design.md §4 My account): 64 px avatar, name, "Member since …", photo
// buttons. The photo is re-encoded by the API (JPEG/PNG, ≤ 5 MB, ≥ 200 px).
export function ProfileRow({ account }: { account: Account }) {
  const fileInput = useRef<HTMLInputElement>(null)
  const [setAvatar, upload] = useSetAvatarMutation()
  const [removeAvatar, removal] = useRemoveAvatarMutation()
  const uploadError = upload.isError ? apiError(upload.error) : null

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = '' // the same file can be chosen again after an error
    if (file) {
      void setAvatar(file)
    }
  }

  return (
    <div className="flex items-center gap-4">
      <span className="flex size-16 flex-none items-center justify-center overflow-hidden rounded-full bg-ink text-xl font-bold text-white">
        {account.avatarUrl ? <img src={account.avatarUrl} alt="" className="size-full object-cover" /> : initialsOf(account)}
      </span>
      <div className="min-w-0 flex-1">
        <p className="truncate text-lg font-extrabold">{account.displayName || account.email}</p>
        <p className="text-sm text-muted">{t('settings.memberSince', { date: memberSince.format(new Date(account.createdAt)) })}</p>
        <div className="-ml-3 flex flex-wrap">
          <Button variant="link" disabled={upload.isLoading} onClick={() => fileInput.current?.click()}>
            {t('settings.changePhoto')}
          </Button>
          {account.avatarUrl && (
            <Button variant="link" className="text-muted" disabled={removal.isLoading} onClick={() => void removeAvatar()}>
              {t('settings.removePhoto')}
            </Button>
          )}
        </div>
        <input
          ref={fileInput}
          type="file"
          accept="image/jpeg,image/png"
          className="sr-only"
          aria-label={t('settings.changePhoto')}
          onChange={onFile}
        />
        {uploadError && (
          <p role="alert" className="text-sm font-semibold text-error">
            {uploadError.code === 'too_large' ? t('settings.photoTooLarge') : (uploadError.fields.photo ?? t('settings.photoFailed'))}
          </p>
        )}
      </div>
    </div>
  )
}

// ProfileForm: name and city (both optional, ≤ 60 characters).
export function ProfileForm({ account }: { account: Account }) {
  const [updateProfile, { isLoading, isSuccess }] = useUpdateProfileMutation()
  const [failed, setFailed] = useState(false)
  const {
    register,
    handleSubmit,
    formState: { errors, isDirty },
    reset,
  } = useForm<ProfileValues>({
    resolver: zodResolver(profileSchema),
    defaultValues: { displayName: account.displayName, city: account.city },
  })

  const onSubmit = async (values: ProfileValues) => {
    setFailed(false)
    try {
      const saved = await updateProfile(values).unwrap()
      reset({ displayName: saved.displayName, city: saved.city })
    } catch {
      setFailed(true)
    }
  }

  return (
    <form onSubmit={(e) => void handleSubmit(onSubmit)(e)} className="space-y-4" noValidate>
      <div className="space-y-1.5">
        <Label htmlFor="displayName">{t('settings.name')}</Label>
        <Input id="displayName" autoComplete="name" aria-invalid={Boolean(errors.displayName)} {...register('displayName')} />
        {errors.displayName && <p className="text-[13px] font-semibold text-error">{errors.displayName.message}</p>}
      </div>
      <div className="space-y-1.5">
        <Label htmlFor="city">{t('settings.city')}</Label>
        <Input id="city" autoComplete="address-level2" aria-invalid={Boolean(errors.city)} {...register('city')} />
        {errors.city && <p className="text-[13px] font-semibold text-error">{errors.city.message}</p>}
      </div>
      <div className="flex items-center gap-3">
        <Button type="submit" disabled={!isDirty || isLoading}>
          {t('common.save')}
        </Button>
        {isSuccess && !isDirty && (
          <span role="status" className="text-sm text-accent">
            {t('settings.saved')}
          </span>
        )}
        {failed && (
          <span role="alert" className="text-sm font-semibold text-error">
            {t('settings.saveFailed')}
          </span>
        )}
      </div>
    </form>
  )
}
