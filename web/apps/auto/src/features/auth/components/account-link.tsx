import { Link } from 'react-router'
import { useGetMeQuery } from '@/features/auth/api/auth-api'
import { t } from '@/lib/i18n'

// AccountLink is the header's right-most item (tablet/desktop): a 40 px dark avatar with
// the user's initial linking to My account, or "Log in" when there is no session.
// The initial comes from the name set in My account, else from the email.
export function AccountLink() {
  const { data: user, isLoading } = useGetMeQuery()

  if (isLoading) {
    return <span className="block size-11" aria-hidden />
  }

  if (!user) {
    return (
      <Link
        to="/login"
        className="flex h-11 items-center rounded-xl border border-line px-4 text-sm font-semibold text-ink hover:bg-surface"
      >
        {t('header.logIn')}
      </Link>
    )
  }

  return (
    <Link to="/account" aria-label={t('header.myAccount')} className="flex size-11 items-center justify-center rounded-full">
      <span className="flex size-10 items-center justify-center rounded-full bg-ink text-sm font-bold text-white" aria-hidden>
        {(user.displayName.trim() || user.email).charAt(0).toUpperCase()}
      </span>
    </Link>
  )
}
