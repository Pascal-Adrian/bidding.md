import { z } from 'zod'
import { t } from '@/lib/i18n'

// Field rules shared by the forms, matching backend/internal/user/requests.go.

// checkEmail: trimmed, required, at most 254 characters, a plain address.
export const emailSchema = z
  .string()
  .trim()
  .min(1, t('auth.error.emailRequired'))
  .max(254, t('register.error.emailTooLong'))
  .pipe(z.email(t('register.error.emailInvalid')))

// checkNewPassword (register, reset): 12–128 characters. The backend counts characters
// (runes), not UTF-16 units, so the length is taken from [...password]: an emoji counts once.
export const newPasswordSchema = z
  .string()
  .refine((pw) => [...pw].length >= 12, t('register.error.passwordTooShort'))
  .refine((pw) => [...pw].length <= 128, t('auth.error.passwordTooLong'))

// VerifyCodeRequest: exactly 6 digits.
export const codeSchema = z.string().trim().regex(/^\d{6}$/, t('code.error.format'))
