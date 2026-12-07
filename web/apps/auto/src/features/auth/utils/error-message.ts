import type { ApiErrorCode } from '@/features/auth/types/user'
import { t, type MessageKey } from '@/lib/i18n'

// errorMessage turns an API error code into the line shown above a form. A form
// passes its own messages for the codes it expects (e.g. invalid_credentials);
// rate limits and anything unexpected share the same wording everywhere.
export function errorMessage(code: ApiErrorCode | undefined, own: Partial<Record<ApiErrorCode, MessageKey>> = {}): string {
  const key = code && own[code]
  if (key) return t(key)
  if (code === 'rate_limited') return t('auth.error.rateLimited')
  return t('auth.error.generic')
}
