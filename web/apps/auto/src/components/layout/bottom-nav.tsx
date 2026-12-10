import { Link } from 'react-router'
import { ChartNoAxesColumn, Heart, House, SquarePlus, UserRound, type LucideIcon } from 'lucide-react'
import { cn } from '@bidding/ui/lib/utils'
import { t, type MessageKey } from '@/lib/i18n'

export type NavItem = 'auctions' | 'watching' | 'sell' | 'bids' | 'account'

type Item = {
  id: NavItem
  to: string
  label: MessageKey
  Icon: LucideIcon
}

// Navigation map (docs/design.md §5): Watching and Bids are two tabs of My activity.
const items: Item[] = [
  { id: 'auctions', to: '/', label: 'nav.auctions', Icon: House },
  { id: 'watching', to: '/activity?tab=watching', label: 'nav.watching', Icon: Heart },
  { id: 'sell', to: '/sell', label: 'nav.sell', Icon: SquarePlus },
  { id: 'bids', to: '/activity', label: 'nav.bids', Icon: ChartNoAxesColumn },
  { id: 'account', to: '/account', label: 'nav.account', Icon: UserRound },
]

// BottomNav (docs/design.md §4): phone only, hidden from md:. Five items, 68 px tall
// (plus the iPhone home-indicator inset); the active one is accent 700.
export function BottomNav({ active }: { active?: NavItem }) {
  return (
    <nav
      aria-label={t('nav.main')}
      className="fixed inset-x-0 bottom-0 z-40 grid grid-cols-5 border-t border-line bg-bg pb-[env(safe-area-inset-bottom)] md:hidden"
    >
      {items.map(({ id, to, label, Icon }) => {
        const isActive = id === active
        return (
          <Link
            key={id}
            to={to}
            aria-current={isActive ? 'page' : undefined}
            className={cn(
              'flex h-17 flex-col items-center justify-center gap-0.75 pb-1.5 text-[11px]',
              isActive ? 'font-bold text-accent' : 'font-medium text-muted',
            )}
          >
            <Icon className="size-5.5" strokeWidth={isActive ? 2 : 1.8} aria-hidden />
            {t(label)}
          </Link>
        )
      })}
    </nav>
  )
}
