import type { FormEvent, ReactNode } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router'
import { Bell, Search, SlidersHorizontal } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { cn } from '@bidding/ui/lib/utils'
import { Wordmark } from '@/components/layout/wordmark'
import { t } from '@/lib/i18n'

export type HeaderProps = {
  // The avatar or "Log in" link (tablet/desktop); composed from the auth feature by the route.
  account?: ReactNode
  hasUnread?: boolean
  // Text tabs of a list page: inside the header on phone, the row under it from tablet up.
  tabs?: ReactNode
  // Shows the filter buttons (phone: inside the search field; tablet: next to the tabs).
  onOpenFilters?: () => void
  // Desktop's inline dropdown filters, on the right of the tabs (they hide themselves below lg).
  filters?: ReactNode
  className?: string
}

// Header (docs/design.md §4 Header). One row of elements that wraps differently:
//   phone   — wordmark + bell, then the search field on its own line (order-last + basis-full),
//             then the tabs;
//   tablet  — wordmark, search (flex-1), "Sell", bell, avatar in one 68 px row;
//   desktop — adds the nav after the wordmark and says "Sell your car"; 72 px, max-width 1280.
export function Header({ account, hasUnread = false, tabs, onOpenFilters, filters, className }: HeaderProps) {
  const { pathname } = useLocation()
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const onAuctions = pathname === '/'
  const q = onAuctions ? (searchParams.get('q') ?? '') : ''

  // The search box searches the auctions page (?q=). There it keeps the tab and the filters
  // (a plain GET form would replace the whole query string); elsewhere it opens the page.
  const search = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const text = String(new FormData(event.currentTarget).get('q') ?? '').trim()
    const next = new URLSearchParams(onAuctions ? searchParams : undefined)
    if (text) {
      next.set('q', text)
    } else {
      next.delete('q')
    }
    const query = next.toString()
    void navigate(query ? `/?${query}` : '/')
  }

  return (
    <header className={cn('sticky top-0 z-40 border-b border-line bg-bg md:border-b-0', className)}>
      <div className="md:border-b md:border-line">
        <div className="mx-auto flex max-w-320 flex-wrap items-center gap-x-4 gap-y-2.5 px-4 pt-1.5 pb-2.5 md:h-17 md:flex-nowrap md:py-0 md:px-6 lg:h-18 lg:gap-8 lg:px-8">
          <Link to="/" aria-label={t('brand.home')} className="flex h-11 flex-1 items-center md:flex-none">
            <Wordmark className="text-[21px] lg:text-[23px]" />
          </Link>

          <nav aria-label={t('nav.main')} className="hidden gap-6.5 font-medium text-ink-2 lg:flex">
            <Link to="/" className="font-bold text-ink">
              {t('nav.auctions')}
            </Link>
            <Link to="/how-it-works" className="hover:text-accent">
              {t('nav.howItWorks')}
            </Link>
          </nav>

          <form
            role="search"
            onSubmit={search}
            className="order-last flex h-11 basis-full items-center gap-2.5 rounded-xl bg-surface pr-1 pl-3.5 focus-within:ring-[3px] focus-within:ring-accent/40 md:order-none md:flex-1 md:basis-auto md:pr-3.5"
          >
            <Search className="size-4.5 flex-none text-muted" aria-hidden />
            <label htmlFor="site-search" className="sr-only">
              {t('search.label')}
            </label>
            {/* 16 px text, so iOS doesn't zoom in on focus. */}
            <input
              // Remounted when the URL's ?q= changes (Back, a link), so it shows the current search.
              key={q}
              id="site-search"
              name="q"
              type="search"
              defaultValue={q}
              maxLength={80}
              placeholder={t('search.placeholder')}
              className="min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted"
            />
            {onOpenFilters && (
              <button
                type="button"
                onClick={onOpenFilters}
                aria-label={t('search.filters')}
                className="flex size-9 flex-none cursor-pointer items-center justify-center rounded-[9px] bg-bg text-ink outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40 md:hidden"
              >
                <SlidersHorizontal className="size-4.5" aria-hidden />
              </button>
            )}
          </form>

          <Button asChild className="hidden px-4.5 font-bold md:inline-flex">
            <Link to="/sell">
              <span className="lg:hidden">{t('nav.sell')}</span>
              <span className="hidden lg:inline">{t('header.sellYourCar')}</span>
            </Link>
          </Button>

          <Link
            to="/notifications"
            aria-label={hasUnread ? `${t('header.notifications')}, ${t('header.unread')}` : t('header.notifications')}
            className="relative -mr-2.5 flex size-11 items-center justify-center rounded-xl hover:bg-surface md:mr-0"
          >
            <Bell className="size-5.5" strokeWidth={1.8} aria-hidden />
            {hasUnread && (
              <span className="absolute top-2.5 right-2.75 size-2 rounded-full border-2 border-bg bg-accent box-content" />
            )}
          </Link>

          {account && <div className="hidden md:block">{account}</div>}
        </div>
      </div>

      {tabs && (
        <div className="mx-auto max-w-320 px-4 md:px-6 lg:px-8">
          <div className="flex items-center justify-between gap-6 md:border-b md:border-line">
            <div className="-mx-4 min-w-0 px-4 md:mx-0 md:px-0">{tabs}</div>
            {onOpenFilters && (
              <Button variant="outline" onClick={onOpenFilters} className="hidden border-line px-3 text-sm md:inline-flex lg:hidden">
                <SlidersHorizontal className="size-4" aria-hidden />
                {t('search.filters')}
              </Button>
            )}
            {filters}
          </div>
        </div>
      )}
    </header>
  )
}
