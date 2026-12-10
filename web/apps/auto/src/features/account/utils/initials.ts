import type { Account } from '@/features/account/types/account'

// initials of the name, else the email's first letter.
export function initialsOf(account: Pick<Account, 'displayName' | 'email'>): string {
  const words = account.displayName.trim().split(/\s+/).filter(Boolean)
  if (words.length === 0) {
    return account.email.charAt(0).toUpperCase()
  }
  return words
    .slice(0, 2)
    .map((w) => [...w][0]?.toUpperCase() ?? '')
    .join('')
}
