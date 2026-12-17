import { useNavigate } from 'react-router'
import { CircleSlash, Gavel, HandCoins, Trophy, TrendingDown } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { cn } from '@bidding/ui/lib/utils'
import {
  useListNotificationsInfiniteQuery,
  useMarkAllNotificationsReadMutation,
  useMarkNotificationReadMutation,
} from '@/features/notifications/api/notifications-api'
import type { Notification } from '@/features/notifications/types/notification'
import { groupOf, targetOf, textKeys, type Group } from '@/features/notifications/utils/notification-text'
import { t, type MessageKey } from '@/lib/i18n'
import { formatAmount } from '@/lib/money'
import { formatAgo } from '@/lib/timer'

const groupLabels: Record<Group, MessageKey> = {
  today: 'notifications.today',
  yesterday: 'notifications.yesterday',
  earlier: 'notifications.earlier',
}

// NotificationsPage (docs/design.md §4 Notifications): "Mark all as read", then the list grouped
// Today · Yesterday · Earlier. Tapping a row marks it read and opens its auction or deal.
export function NotificationsPage() {
  const { data, isLoading, isError, refetch, hasNextPage, fetchNextPage, isFetchingNextPage } =
    useListNotificationsInfiniteQuery()
  const [markAll, { isLoading: markingAll }] = useMarkAllNotificationsReadMutation()
  const pages = data?.pages ?? []
  const items = pages.flatMap((p) => p.notifications)
  const unread = pages[0]?.unreadCount ?? 0
  const now = new Date()

  const groups = new Map<Group, Notification[]>()
  for (const n of items) {
    const g = groupOf(new Date(n.createdAt), now)
    groups.set(g, [...(groups.get(g) ?? []), n])
  }

  return (
    <div className="mx-auto max-w-190">
      <div className="flex items-center justify-between gap-4 pb-2">
        <h1 className="text-[26px] font-extrabold tracking-tight md:text-[30px]">{t('notifications.title')}</h1>
        <Button variant="ghost" className="px-2 text-accent" disabled={unread === 0 || markingAll} onClick={() => void markAll()}>
          {t('notifications.markAllRead')}
        </Button>
      </div>

      {isLoading && <NotificationSkeletons />}
      {isError && (
        <p className="py-8 text-muted">
          {t('notifications.error')}{' '}
          <button type="button" className="font-semibold text-accent" onClick={() => void refetch()}>
            {t('list.retry')}
          </button>
        </p>
      )}
      {!isLoading && !isError && items.length === 0 && <p className="py-8 text-muted">{t('notifications.empty')}</p>}

      {(['today', 'yesterday', 'earlier'] as const).map((g) => {
        const list = groups.get(g)
        if (!list) {
          return null
        }
        return (
          <section key={g} aria-labelledby={`group-${g}`} className="pt-4">
            <h2 id={`group-${g}`} className="pb-1 text-[13px] font-bold tracking-wide text-muted uppercase">
              {t(groupLabels[g])}
            </h2>
            <ul className="divide-y divide-line">
              {list.map((n) => (
                <li key={n.id}>
                  <NotificationRow notification={n} now={now} />
                </li>
              ))}
            </ul>
          </section>
        )
      })}

      {hasNextPage && (
        <Button variant="outline" className="mt-6 w-full" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          {t('common.showMore')}
        </Button>
      )}
    </div>
  )
}

const icons = {
  outbid: TrendingDown,
  auction_won: Trophy,
  auction_sold: Trophy,
  reserve_not_met: HandCoins,
  negotiation_offer: HandCoins,
  second_chance_offer: Gavel,
  second_chance_accepted: Gavel,
  auction_unsold: CircleSlash,
  deal_declined: CircleSlash,
  deal_expired: CircleSlash,
  deal_closed: CircleSlash,
}

function NotificationRow({ notification: n, now }: { notification: Notification; now: Date }) {
  const navigate = useNavigate()
  const [markRead] = useMarkNotificationReadMutation()
  const unread = n.readAt === null
  const { title, body } = textKeys(n)
  const Icon = icons[n.kind]
  // The copy of the kinds without an amount has no {{amount}} placeholder.
  const amount =
    n.amount !== undefined && n.currency ? formatAmount({ amountMinor: n.amount, currency: n.currency }) : ''
  // Dark for what needs a reaction (outbid), solid accent for wins, accent-soft for the rest.
  const tone =
    n.kind === 'outbid' ? 'bg-ink text-white' : n.kind === 'auction_won' && n.role !== 'seller' ? 'bg-accent text-white' : 'bg-accent-soft text-accent'

  const open = () => {
    if (unread) {
      void markRead(n.id)
    }
    void navigate(targetOf(n))
  }

  return (
    <button type="button" onClick={open} className="flex w-full cursor-pointer items-start gap-3 py-3.5 text-left">
      <span className={cn('flex size-10 flex-none items-center justify-center rounded-full', tone)} aria-hidden>
        <Icon className="size-4.5" />
      </span>
      <span className="min-w-0 flex-1">
        <span className={cn('block text-[15px] leading-snug', unread ? 'font-extrabold' : 'font-semibold')}>{t(title)}</span>
        <span className="block text-sm text-ink-2">
          {t(body, { title: n.listingTitle, amount })}
        </span>
        <span className="block pt-0.5 text-[13px] text-muted">{formatAgo(new Date(n.createdAt), now)}</span>
      </span>
      {unread && (
        <span className="mt-1.5 size-2.5 flex-none rounded-full bg-accent">
          <span className="sr-only">{t('header.unread')}</span>
        </span>
      )}
    </button>
  )
}

function NotificationSkeletons() {
  return (
    <ul aria-hidden className="divide-y divide-line">
      {[0, 1, 2, 3].map((i) => (
        <li key={i} className="flex gap-3 py-3.5">
          <Skeleton className="size-10 rounded-full" />
          <div className="flex-1 space-y-2">
            <Skeleton className="h-4 w-3/5" />
            <Skeleton className="h-3.5 w-4/5" />
          </div>
        </li>
      ))}
    </ul>
  )
}
