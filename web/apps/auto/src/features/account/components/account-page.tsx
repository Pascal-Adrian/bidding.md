import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { useGetAccountQuery } from '@/features/account/api/account-api'
import { DeleteAccountDialog } from '@/features/account/components/delete-account-dialog'
import { NotificationSwitches } from '@/features/account/components/notification-switches'
import { ProfileForm, ProfileRow } from '@/features/account/components/profile-section'
import { SecuritySection } from '@/features/account/components/security-section'
import { t, type MessageKey } from '@/lib/i18n'

const sections: { id: string; title: MessageKey }[] = [
  { id: 'personal', title: 'settings.personal' },
  { id: 'bidding', title: 'settings.bidding' },
  { id: 'security', title: 'settings.security' },
  { id: 'notifications', title: 'settings.notifications' },
  { id: 'language', title: 'settings.language' },
]

type AccountPageProps = {
  // Log out lives in the auth feature; the route passes it in.
  onLogOut: () => void
  // After the account is deleted (the session is gone): the route leaves the page.
  onDeleted: () => void
}

// AccountPage (docs/design.md §4 My account): profile row, then Personal details · Bidding ·
// Security · Notifications · Interface language · Log out / Delete account. Phone: one
// column; tablet/desktop: a left section nav (anchors) and the content.
export function AccountPage({ onLogOut, onDeleted }: AccountPageProps) {
  const { data: account, isLoading, isError, refetch } = useGetAccountQuery()
  const [deleting, setDeleting] = useState(false)

  if (isLoading) {
    return <Skeleton className="mx-auto h-96 max-w-180" aria-hidden />
  }
  if (isError || !account) {
    return (
      <div role="alert" className="flex flex-col items-start gap-3 py-8">
        <p className="text-ink-2">{t('settings.error.load')}</p>
        <Button variant="outline" onClick={() => void refetch()}>
          {t('list.retry')}
        </Button>
      </div>
    )
  }

  return (
    <div className="mx-auto grid max-w-260 gap-8 md:grid-cols-[200px_minmax(0,560px)] lg:grid-cols-[240px_minmax(0,720px)]">
      <nav aria-label={t('settings.sections')} className="hidden md:sticky md:top-24 md:block md:self-start">
        <ul className="space-y-1">
          {sections.map((s) => (
            <li key={s.id}>
              <a href={`#${s.id}`} className="flex h-11 items-center rounded-xl px-3 font-semibold text-ink-2 hover:bg-surface">
                {t(s.title)}
              </a>
            </li>
          ))}
        </ul>
      </nav>

      <div className="min-w-0 space-y-8">
        <h1 className="text-[26px] font-extrabold tracking-tight md:text-[30px]">{t('settings.title')}</h1>
        <ProfileRow account={account} />

        <Section id="personal" title="settings.personal">
          <dl className="divide-y divide-line pb-4">
            <Fact label="settings.email" value={account.email} confirmed={account.emailVerified} />
            <Fact label="settings.phone" value={account.phone ?? t('settings.notSet')} confirmed={account.phoneVerified} />
          </dl>
          <ProfileForm account={account} />
        </Section>

        <Section id="bidding" title="settings.bidding">
          <p className="font-semibold">{t('settings.bidLimit')}</p>
          <p className="text-sm text-muted">{t('settings.bidLimitNote')}</p>
        </Section>

        <Section id="security" title="settings.security">
          <SecuritySection />
        </Section>

        <Section id="notifications" title="settings.notifications">
          <p className="text-sm text-muted">{t('settings.notificationsNote')}</p>
          <NotificationSwitches prefs={account.notifications} />
        </Section>

        <Section id="language" title="settings.language">
          {/* Romanian and Russian come after the MVP (CLAUDE.md): only English can be picked. */}
          <div role="radiogroup" aria-label={t('settings.language')} className="inline-flex rounded-xl bg-surface p-1">
            <span role="radio" aria-checked="true" className="flex h-10 items-center rounded-[9px] bg-bg px-4 font-semibold shadow-sm">
              {t('settings.lang.en')}
            </span>
            <span role="radio" aria-checked="false" aria-disabled="true" className="flex h-10 items-center px-4 text-muted">
              {t('settings.lang.ro')}
            </span>
            <span role="radio" aria-checked="false" aria-disabled="true" className="flex h-10 items-center px-4 text-muted">
              {t('settings.lang.ru')}
            </span>
          </div>
          <p className="pt-2 text-[13px] text-muted">{t('settings.languageSoon')}</p>
        </Section>

        <div className="flex flex-col items-start gap-1 border-t border-line pt-6">
          {account.role === 'admin' && (
            <Button asChild variant="link" className="px-0">
              <Link to="/admin">{t('settings.moderation')}</Link>
            </Button>
          )}
          <Button variant="outline" onClick={onLogOut}>
            {t('settings.logOut')}
          </Button>
          <Button variant="ghost" className="text-error" onClick={() => setDeleting(true)}>
            {t('settings.deleteAccount')}
          </Button>
        </div>
      </div>

      <DeleteAccountDialog open={deleting} onOpenChange={setDeleting} onDeleted={onDeleted} />
    </div>
  )
}

function Section({ id, title, children }: { id: string; title: MessageKey; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className="scroll-mt-24">
      <h2 id={`${id}-title`} className="pb-2 text-lg font-extrabold">
        {t(title)}
      </h2>
      {children}
    </section>
  )
}

function Fact({ label, value, confirmed }: { label: MessageKey; value: string; confirmed: boolean }) {
  return (
    <div className="flex items-center justify-between gap-3 py-3">
      <div className="min-w-0">
        <dt className="text-[13px] text-muted">{t(label)}</dt>
        <dd className="truncate font-semibold">{value}</dd>
      </div>
      {confirmed && (
        <span className="inline-flex h-6 flex-none items-center rounded-md bg-accent-soft px-2 text-[12px] font-bold text-accent">
          {t('settings.confirmed')}
        </span>
      )}
    </div>
  )
}
