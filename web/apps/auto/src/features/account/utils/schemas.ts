import { z } from 'zod'
import { t } from '@/lib/i18n'

const MAX_PROFILE = 60

// The same limits as the API (ProfileRequest.Validate, checkNewPassword): lengths in characters
// (runes), so an emoji counts once.
const runes = (s: string) => [...s.trim()].length

export const profileSchema = z.object({
  displayName: z.string().refine((s) => runes(s) <= MAX_PROFILE, t('settings.error.tooLong', { max: MAX_PROFILE })),
  city: z.string().refine((s) => runes(s) <= MAX_PROFILE, t('settings.error.tooLong', { max: MAX_PROFILE })),
})

export type ProfileValues = z.infer<typeof profileSchema>

export const passwordSchema = z.object({
  currentPassword: z.string().min(1, t('settings.error.currentRequired')),
  newPassword: z
    .string()
    .refine((pw) => [...pw].length >= 12, t('settings.error.passwordTooShort'))
    .refine((pw) => [...pw].length <= 128, t('settings.error.passwordTooLong')),
})

export type PasswordValues = z.infer<typeof passwordSchema>
