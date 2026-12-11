import { useState, type FormEvent } from 'react'
import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { Textarea } from '@bidding/ui/components/textarea'
import { cn } from '@bidding/ui/lib/utils'
import {
  useGetDealReportsQuery,
  useGetModeratorThreadQuery,
  usePostModeratorMessageMutation,
} from '@/features/admin/api/admin-api'
import { DealActions } from '@/features/admin/components/deal-actions'
import { Chip, Eyebrow, SectionTitle } from '@/features/admin/components/master-detail'
import type { AdminDeal, DealParty, ModeratorMessage } from '@/features/admin/types/admin'
import { dealChip, formatDateTime, personName } from '@/features/admin/utils/format'
import { t } from '@/lib/i18n'
import { formatAmount } from '@/lib/money'

const MAX_MESSAGE = 2000
const TOTAL_STEPS = 5 // four checklist steps and the confirmation

// DealDetail is one finished auction for a moderator: the facts strip, the report or overdue
// banner, the whole conversation, the "Message both users as Moderator" composer and the
// actions the deal's state allows.
export function DealDetail({ deal, moderatorId }: { deal: AdminDeal; moderatorId: string }) {
  const chip = dealChip[deal.status]
  const party = (p: DealParty) => ({
    value: personName(p),
    sub: deal.orderStatus ? t('admin.deal.steps', { done: p.steps, total: TOTAL_STEPS }) : t('admin.deal.noOrder'),
  })
  const facts = [
    {
      label: t(deal.auctionState === 'negotiation' ? 'admin.deal.highBid' : 'admin.deal.finalPrice'),
      value: deal.price > 0 ? formatAmount({ amountMinor: deal.price, currency: deal.currency }) : '—',
      sub: t(!deal.hasReserve ? 'admin.deal.noReserve' : deal.reserveMet ? 'admin.deal.reserveMet' : 'admin.deal.reserveNotMet'),
    },
    { label: t('admin.deal.buyer'), ...party(deal.buyer) },
    { label: t('admin.deal.seller'), ...party(deal.seller) },
  ]

  return (
    <article className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <Eyebrow>{t('admin.deal.ended', { when: formatDateTime(deal.endedAt) })}</Eyebrow>
          <h2 className="mt-1 text-2xl font-extrabold tracking-[-0.02em]">{deal.title}</h2>
        </div>
        <Chip kind={chip.kind}>{t(chip.label)}</Chip>
      </div>

      <dl className="grid grid-cols-3 border-y border-line">
        {facts.map((f) => (
          <div key={f.label} className="min-w-0 py-2.5 pr-2.5">
            <dt className="text-[12px] text-muted">{f.label}</dt>
            <dd className="truncate font-bold">{f.value}</dd>
            <dd className="text-[12px] text-muted">{f.sub}</dd>
          </div>
        ))}
      </dl>

      {deal.status !== 'resolved' && <Banners deal={deal} />}

      <div>
        <SectionTitle>{t('admin.deal.conversation')}</SectionTitle>
        <Conversation deal={deal} />
      </div>

      <Composer threadId={deal.threadId} />

      <DealActions deal={deal} moderatorId={moderatorId} />
    </article>
  )
}

// Banners: the dark line for each report, and for a missed deadline.
function Banners({ deal }: { deal: AdminDeal }) {
  const { data: reports = [] } = useGetDealReportsQuery(deal.threadId, { skip: deal.reports === 0 })
  const lines = reports.map((r) =>
    t('admin.deal.reportLine', {
      who: personName(r.reporterRole === 'buyer' ? deal.buyer : deal.seller),
      role: t(r.reporterRole === 'buyer' ? 'admin.deal.roleBuyer' : 'admin.deal.roleSeller'),
      reason: r.reason,
    }),
  )
  if (deal.overdueAt) {
    lines.push(t('admin.deal.overdueLine', { when: formatDateTime(deal.deadlineAt ?? deal.overdueAt) }))
  }
  if (lines.length === 0) {
    return null
  }
  return (
    <div role="note" className="flex items-start gap-2.5 rounded-xl bg-ink p-3 text-white">
      <span aria-hidden className="flex size-5.5 flex-none items-center justify-center rounded-full bg-white text-[13px] font-extrabold text-ink">
        !
      </span>
      <div className="space-y-1 text-sm">
        {lines.map((line) => (
          <p key={line}>{line}</p>
        ))}
      </div>
    </div>
  )
}

// Conversation: the buyer's bubbles on the right, the seller's on the left, moderator posts in
// accent-soft with a blue "Moderator" label; a reported message is outlined and tagged.
function Conversation({ deal }: { deal: AdminDeal }) {
  const { data: thread, isLoading, isError } = useGetModeratorThreadQuery(deal.threadId)
  if (isLoading) {
    return <Skeleton className="h-40 w-full" />
  }
  if (isError || !thread) {
    return <p className="text-muted">{t('admin.loadError')}</p>
  }
  const who = (m: ModeratorMessage) =>
    m.authorRole === 'moderator'
      ? t('complete.moderator')
      : `${personName(m.authorRole === 'buyer' ? deal.buyer : deal.seller)} · ${t(m.authorRole === 'buyer' ? 'admin.deal.roleBuyer' : 'admin.deal.roleSeller')}`

  return (
    <ol aria-label={t('admin.deal.conversation')} className="flex flex-col gap-2.5 rounded-xl border border-line p-3">
      {thread.messages.length === 0 && <li className="self-center text-sm text-muted">{t('admin.deal.noMessages')}</li>}
      {thread.messages.map((m) => {
        const reported = (m.reports ?? 0) > 0
        const right = m.authorRole === 'buyer'
        return (
          <li key={m.id} className={cn('flex max-w-[86%] flex-col gap-0.75', right ? 'items-end self-end' : 'items-start self-start')}>
            <span className={cn('text-[12px] font-bold', m.authorRole === 'moderator' ? 'text-accent' : 'text-ink-2')}>
              {who(m)}
              {reported && (
                <>
                  {' · '}
                  <span className="rounded bg-surface px-1.5 py-px text-ink">{t('admin.deal.reported')}</span>
                </>
              )}
            </span>
            <p
              className={cn(
                'rounded-xl px-3 py-2.5 text-sm leading-snug break-words whitespace-pre-wrap',
                m.authorRole === 'moderator'
                  ? 'bg-accent-soft text-ink'
                  : reported
                    ? 'bg-bg text-ink shadow-[inset_0_0_0_2px_var(--color-ink)]'
                    : right
                      ? 'bg-line text-ink'
                      : 'bg-surface text-ink',
              )}
            >
              {m.body}
            </p>
            <span className="text-[11px] text-muted">{formatDateTime(m.createdAt)}</span>
          </li>
        )
      })}
    </ol>
  )
}

// Composer posts as "Moderator" (moderators may post in a closed thread too).
function Composer({ threadId }: { threadId: string }) {
  const [post, { isLoading, isError }] = usePostModeratorMessageMutation()
  const [draft, setDraft] = useState('')
  const body = draft.trim()

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!body) {
      return
    }
    try {
      await post({ threadId, body }).unwrap()
      setDraft('')
    } catch {
      // the alert below says so; the draft stays
    }
  }

  return (
    <form onSubmit={(e) => void onSubmit(e)}>
      <div className="flex items-end gap-2">
        <label htmlFor="moderator-message" className="sr-only">
          {t('admin.deal.composerLabel')}
        </label>
        <Textarea
          id="moderator-message"
          rows={1}
          maxLength={MAX_MESSAGE}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t('admin.deal.composerPlaceholder')}
          className="min-h-12 flex-1 resize-none"
        />
        <Button type="submit" className="h-12 bg-ink font-bold hover:bg-ink/90" disabled={!body || isLoading}>
          {t('complete.send')}
        </Button>
      </div>
      {isError && (
        <p role="alert" className="pt-2 text-sm font-semibold text-error">
          {t('complete.sendFailed')}
        </p>
      )}
    </form>
  )
}
