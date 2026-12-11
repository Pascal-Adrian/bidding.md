import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { Wordmark } from '@/components/layout/wordmark'
import { initials } from '@/features/admin/utils/format'
import { t } from '@/lib/i18n'

type AdminShellProps = {
  moderatorName: string // display name, or email until one is set
  children: ReactNode
}

// AdminShell (docs/design.md §4 Admin — moderation): the dark header with the "Admin" label and
// the moderator, over a page as wide as the rest of the site (max 1280). No bottom nav.
export function AdminShell({ moderatorName, children }: AdminShellProps) {
  return (
    <div className="flex min-h-dvh flex-col">
      <header className="sticky top-0 z-40 bg-ink text-white">
        <div className="mx-auto flex h-14 max-w-320 items-center justify-between gap-4 px-4 md:h-16 md:px-6 lg:px-8">
          <Link to="/" aria-label={t('brand.home')} className="flex h-11 min-w-0 items-center gap-2">
            <Wordmark onDark className="text-[19px] md:text-[21px]" />
            <span className="text-xs font-bold tracking-[.05em] text-on-dark-muted uppercase">{t('admin.label')}</span>
          </Link>
          <span className="flex min-w-0 items-center gap-2.5 text-sm text-line-strong">
            <span className="hidden truncate md:inline">{moderatorName}</span>
            <span
              aria-hidden
              className="flex size-9 flex-none items-center justify-center rounded-full bg-white/15 text-[13px] font-bold text-white"
            >
              {initials(moderatorName)}
            </span>
          </span>
        </div>
      </header>
      <main className="mx-auto w-full max-w-320 flex-1 px-4 pt-5 pb-10 md:px-6 md:pt-7 lg:px-8 lg:pb-12">{children}</main>
    </div>
  )
}
