import { Switch } from '@bidding/ui/components/switch'
import { useUpdateNotificationsMutation } from '@/features/account/api/account-api'
import type { NotificationPrefs } from '@/features/account/types/account'
import { t, type MessageKey } from '@/lib/i18n'

const rows: { key: keyof NotificationPrefs; title: MessageKey; sub: MessageKey }[] = [
  { key: 'outbid', title: 'settings.notify.outbid', sub: 'settings.notify.outbidSub' },
  { key: 'watched', title: 'settings.notify.watched', sub: 'settings.notify.watchedSub' },
  { key: 'results', title: 'settings.notify.myAuctions', sub: 'settings.notify.myAuctionsSub' },
  { key: 'news', title: 'settings.notify.news', sub: 'settings.notify.newsSub' },
]

// NotificationSwitches: four toggles (Switch primitive), each saved at once (the cache flips
// first and is put back if the API refuses).
export function NotificationSwitches({ prefs }: { prefs: NotificationPrefs }) {
  const [update] = useUpdateNotificationsMutation()

  return (
    <ul className="divide-y divide-line">
      {rows.map(({ key, title, sub }) => (
        <li key={key} className="flex items-center justify-between gap-4 py-2">
          <div>
            <p id={`notify-${key}`} className="font-semibold">
              {t(title)}
            </p>
            <p className="text-[13px] text-muted">{t(sub)}</p>
          </div>
          <Switch
            aria-labelledby={`notify-${key}`}
            checked={prefs[key]}
            onCheckedChange={(checked) => void update({ ...prefs, [key]: checked })}
          />
        </li>
      ))}
    </ul>
  )
}
