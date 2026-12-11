import { useState, type FormEvent } from 'react'
import { Search } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@bidding/ui/components/dialog'
import { Label } from '@bidding/ui/components/label'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { Textarea } from '@bidding/ui/components/textarea'
import { useGetUsersInfiniteQuery, useReactivateUserMutation, useSuspendUserMutation } from '@/features/admin/api/admin-api'
import { DaysPicker } from '@/features/admin/components/days-picker'
import { Chip } from '@/features/admin/components/master-detail'
import type { AdminUser } from '@/features/admin/types/admin'
import { SUSPEND_DAYS } from '@/features/admin/utils/actions'
import { errorInfo } from '@/features/admin/utils/api-error'
import { formatDateTime, initials, personName, userSummary } from '@/features/admin/utils/format'
import { t } from '@/lib/i18n'

const MAX_NOTE = 500

// UsersTab lists accounts (newest first, searchable by email or name) with Suspend /
// Reactivate. Suspending ends every session of the user at once.
export function UsersTab({ moderatorId }: { moderatorId: string }) {
  const [query, setQuery] = useState('')
  const { data, isLoading, isError, hasNextPage, fetchNextPage, isFetchingNextPage } = useGetUsersInfiniteQuery(query)
  const [reactivate] = useReactivateUserMutation()
  const [suspending, setSuspending] = useState<AdminUser>()
  const [error, setError] = useState('')

  const onSearch = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setQuery(String(new FormData(e.currentTarget).get('q') ?? '').trim())
  }

  const onReactivate = async (u: AdminUser) => {
    setError('')
    try {
      await reactivate(u.id).unwrap()
    } catch (err) {
      const { code, message } = errorInfo(err)
      setError(code === 'request_refused' && message ? message : t('admin.actionFailed'))
    }
  }

  const users = data?.pages.flatMap((p) => p.users) ?? []

  return (
    <div className="mt-4">
      <form role="search" onSubmit={onSearch} className="flex h-11 max-w-110 items-center gap-2.5 rounded-xl bg-surface px-3.5 focus-within:ring-[3px] focus-within:ring-accent/40">
        <Search className="size-4.5 flex-none text-muted" aria-hidden />
        <label htmlFor="admin-user-search" className="sr-only">
          {t('admin.users.search')}
        </label>
        <input
          id="admin-user-search"
          name="q"
          type="search"
          maxLength={100}
          defaultValue={query}
          placeholder={t('admin.users.search')}
          className="min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-muted"
        />
      </form>
      <p className="mt-3.5 mb-1 text-[13px] text-muted">{t('admin.users.note')}</p>
      {error && (
        <p role="alert" className="py-2 text-sm font-semibold text-error">
          {error}
        </p>
      )}

      {isLoading ? (
        <Skeleton className="h-60 w-full" />
      ) : isError ? (
        <p className="text-muted">{t('admin.loadError')}</p>
      ) : users.length === 0 ? (
        <p className="py-4 text-muted">{t('admin.users.empty')}</p>
      ) : (
        <ul aria-label={t('admin.tab.users')}>
          {users.map((u) => {
            const canAct = u.role !== 'admin' && u.id !== moderatorId
            return (
              <li key={u.id} className="flex flex-wrap items-center gap-3 border-b border-line-soft py-3 md:flex-nowrap">
                <span aria-hidden className="flex size-10 flex-none items-center justify-center rounded-full bg-surface text-[13px] font-bold">
                  {initials(personName(u))}
                </span>
                <span className="min-w-0 flex-1 basis-40">
                  <span className="block truncate font-bold">{personName(u)}</span>
                  {u.name && <span className="block truncate text-[13px] text-muted">{u.email}</span>}
                  <span className="block text-[13px] text-muted">{userSummary(u)}</span>
                </span>
                {u.role === 'admin' && <Chip kind="neutral">{t('admin.users.admin')}</Chip>}
                <Chip kind={u.suspended ? 'dark' : 'soft'}>
                  {u.suspended && u.suspendedUntil
                    ? t('admin.users.suspendedUntil', { when: formatDateTime(u.suspendedUntil) })
                    : t('admin.users.active')}
                </Chip>
                {canAct && (
                  <Button
                    variant="outline"
                    className="px-3.5 text-sm font-bold"
                    onClick={() => (u.suspended ? void onReactivate(u) : setSuspending(u))}
                    aria-label={`${t(u.suspended ? 'admin.users.reactivate' : 'admin.users.suspend')}: ${personName(u)}`}
                  >
                    {t(u.suspended ? 'admin.users.reactivate' : 'admin.users.suspend')}
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {hasNextPage && (
        <Button variant="outline" className="mt-4" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          {t('common.showMore')}
        </Button>
      )}
      {suspending && <SuspendDialog key={suspending.id} user={suspending} onClose={() => setSuspending(undefined)} />}
    </div>
  )
}

function SuspendDialog({ user, onClose }: { user: AdminUser; onClose: () => void }) {
  const [suspend, { isLoading }] = useSuspendUserMutation()
  const [days, setDays] = useState(SUSPEND_DAYS[1])
  const [note, setNote] = useState('')
  const [error, setError] = useState('')

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      await suspend({ userId: user.id, days, note: note.trim() }).unwrap()
      onClose()
    } catch (err) {
      const { code, message } = errorInfo(err)
      setError(code === 'request_refused' && message ? message : t('admin.actionFailed'))
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent closeLabel={t('common.close')}>
        <DialogHeader>
          <DialogTitle>{t('admin.users.suspendTitle', { name: personName(user) })}</DialogTitle>
          <DialogDescription>{t('admin.users.suspendBody')}</DialogDescription>
        </DialogHeader>
        <form onSubmit={(e) => void onSubmit(e)} className="space-y-4">
          <DaysPicker days={days} onChange={setDays} />
          <div className="space-y-1.5">
            <Label htmlFor="suspend-note">{t('admin.users.reason')}</Label>
            <Textarea id="suspend-note" rows={3} maxLength={MAX_NOTE} value={note} onChange={(e) => setNote(e.target.value)} />
          </div>
          {error && (
            <p role="alert" className="text-sm font-semibold text-error">
              {error}
            </p>
          )}
          <Button type="submit" size="form" className="bg-ink hover:bg-ink/90" disabled={isLoading}>
            {t('admin.users.suspend')}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
