import { Link } from 'react-router'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { AppShell } from '@/components/layout/app-shell'
import { t } from '@/lib/i18n'

// NotFoundRoute answers every URL no other route matches (path '*'), instead of the error
// boundary's "Something went wrong". Error pages aren't designed yet (docs/design.md §6).
export function NotFoundRoute() {
  const { account, hasUnread } = useHeaderParts()
  return (
    <AppShell account={account} hasUnread={hasUnread}>
      <div className="mx-auto flex max-w-180 flex-col gap-3 pt-6">
        <h1 className="text-[26px] font-extrabold tracking-tight md:text-[30px]">{t('notFound.title')}</h1>
        <p className="text-ink-2">{t('notFound.text')}</p>
        <Link to="/" className="flex min-h-11 items-center self-start font-bold text-accent">
          {t('notFound.home')}
        </Link>
      </div>
    </AppShell>
  )
}
