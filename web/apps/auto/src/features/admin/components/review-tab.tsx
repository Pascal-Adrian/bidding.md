import { useState, type FormEvent } from 'react'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { NativeSelect } from '@bidding/ui/components/native-select'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { Textarea } from '@bidding/ui/components/textarea'
import { cn } from '@bidding/ui/lib/utils'
import { formatLocation } from '@/config/regions'
import { useApproveListingMutation, useGetReviewQueueQuery, useRejectListingMutation } from '@/features/admin/api/admin-api'
import { Eyebrow, Fact, ListRow, MasterDetail, SectionTitle } from '@/features/admin/components/master-detail'
import type { CheckName, QueueItem } from '@/features/admin/types/admin'
import { errorInfo } from '@/features/admin/utils/api-error'
import { formatDateTime, formatMonthYear, initials, personName } from '@/features/admin/utils/format'
import { t, type MessageKey } from '@/lib/i18n'
import { formatAmount, formatEur } from '@/lib/money'

const MAX_REASON = 1000 // catalog's limit on a rejection reason
const DURATIONS = [7, 10, 14] // days, as the sell form offers

const REASONS: MessageKey[] = [
  'admin.review.reason.photos',
  'admin.review.reason.details',
  'admin.review.reason.price',
  'admin.review.reason.description',
]

const CHECK_LABELS: Record<CheckName, MessageKey> = {
  vin: 'admin.review.check.vin',
  photos: 'admin.review.check.photos',
  mileage: 'admin.review.check.mileage',
  price: 'admin.review.check.price',
}

// flagOf is the dark chip of a queue row: the first failed check, else "Resubmitted".
function flagOf(item: QueueItem): string | undefined {
  const failed = item.checks.find((c) => !c.ok)
  if (failed?.name === 'photos') {
    return t('admin.review.flag.photos', { count: item.photos.length })
  }
  if (failed) {
    return t(`admin.review.flag.${failed.name}`)
  }
  return item.resubmitted ? t('admin.review.flag.resubmitted') : undefined
}

// ReviewTab is "To review": the queue of pending car listings and the selected one's detail.
export function ReviewTab() {
  const { data: queue, isLoading, isError } = useGetReviewQueueQuery()
  const [selectedId, setSelectedId] = useState<string>()
  const [open, setOpen] = useState(false)
  const [notice, setNotice] = useState('')

  if (isLoading) {
    return <Skeleton className="mt-4 h-60 w-full" />
  }
  if (isError || !queue) {
    return <p className="mt-4 text-muted">{t('admin.loadError')}</p>
  }

  // The selection falls back to the first listing (also after one was reviewed and left).
  const selected = queue.find((q) => q.listingId === selectedId) ?? queue[0]

  const onDone = (message: string) => {
    setNotice(message)
    setOpen(false)
    setSelectedId(undefined)
  }

  return (
    <>
      {notice && (
        <p role="status" className="mt-3 rounded-[10px] bg-accent-soft px-3 py-2.5 text-sm font-semibold text-accent">
          {notice}
        </p>
      )}
      <MasterDetail
        showDetail={open}
        onBack={() => setOpen(false)}
        list={
          queue.length === 0 ? (
            <p className="py-4 text-muted">{t('admin.review.empty')}</p>
          ) : (
            <ul aria-label={t('admin.tab.queue')}>
              {queue.map((q) => {
                const flag = flagOf(q)
                return (
                  <ListRow
                    key={q.listingId}
                    title={q.title}
                    sub={`${formatDateTime(q.submittedAt)} · ${personName(q.seller)}`}
                    photo={q.photos[0]}
                    chip={flag ? { label: flag, kind: 'dark' } : undefined}
                    selected={q.listingId === selected?.listingId}
                    onSelect={() => {
                      setSelectedId(q.listingId)
                      setOpen(true)
                      setNotice('')
                    }}
                  />
                )
              })}
            </ul>
          )
        }
        detail={selected && <ReviewDetail key={selected.listingId} item={selected} onDone={onDone} />}
      />
    </>
  )
}

function ReviewDetail({ item, onDone }: { item: QueueItem; onDone: (message: string) => void }) {
  const [approve, { isLoading: approving }] = useApproveListingMutation()
  const [reject, { isLoading: rejecting }] = useRejectListingMutation()
  const [fixing, setFixing] = useState(false)
  const [reasons, setReasons] = useState<MessageKey[]>([])
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')
  // The seller's proposed start has passed while the listing waited: the moderator picks one.
  const [needsWindow, setNeedsWindow] = useState(false)
  const [start, setStart] = useState('')
  const [days, setDays] = useState(7)
  const c = item.car

  const reason = [reasons.map((r) => t(r)).join(', '), message.trim()].filter(Boolean).join('. ')

  const onApprove = async () => {
    setError('')
    let window: { startsAt: string; endsAt: string } | undefined
    if (needsWindow) {
      const startsAt = new Date(start) // datetime-local: the moderator's own time zone
      if (Number.isNaN(startsAt.getTime())) {
        setError(t('admin.review.error.window'))
        return
      }
      window = { startsAt: startsAt.toISOString(), endsAt: new Date(startsAt.getTime() + days * 86_400_000).toISOString() }
    }
    try {
      await approve({ listingId: item.listingId, ...window }).unwrap()
      onDone(t('admin.review.approved', { title: item.title }))
    } catch (err) {
      const { code, fields } = errorInfo(err)
      if (code === 'validation_failed' && (fields?.startsAt || fields?.endsAt)) {
        setNeedsWindow(true)
        setError(t('admin.review.error.startPassed'))
      } else if (code === 'not_pending_review') {
        setError(t('admin.review.error.notPending'))
      } else {
        setError(t('admin.actionFailed'))
      }
    }
  }

  const onReject = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    if (!reason) {
      setError(t('admin.review.error.reasonRequired'))
      return
    }
    try {
      await reject({ listingId: item.listingId, reason }).unwrap()
      onDone(t('admin.review.sentBack', { title: item.title }))
    } catch (err) {
      setError(errorInfo(err).code === 'not_pending_review' ? t('admin.review.error.notPending') : t('admin.actionFailed'))
    }
  }

  const toggleReason = (r: MessageKey) => setReasons((rs) => (rs.includes(r) ? rs.filter((x) => x !== r) : [...rs, r]))

  return (
    <article className="flex flex-col gap-4">
      <div>
        <Eyebrow>
          {t(item.resubmitted ? 'admin.review.resubmittedAt' : 'admin.review.submittedAt', { when: formatDateTime(item.submittedAt) })}
        </Eyebrow>
        <h2 className="mt-1 text-2xl font-extrabold tracking-[-0.02em]">{item.title}</h2>
        {c.highlights && <p className="text-sm text-ink-2">{c.highlights}</p>}
      </div>

      <ul aria-label={t('admin.review.photos')} className="grid grid-cols-3 gap-1.5 md:grid-cols-5">
        {item.photos.map((src, i) => (
          <li key={src}>
            <a href={src} target="_blank" rel="noreferrer">
              <img src={src} alt={t('admin.review.photoAlt', { n: i + 1 })} className="aspect-4/3 w-full rounded-md bg-placeholder object-cover" />
            </a>
          </li>
        ))}
      </ul>

      <div className="flex items-center gap-2.5 text-sm">
        <span aria-hidden className="flex size-9 flex-none items-center justify-center rounded-full bg-surface text-[13px] font-bold">
          {initials(personName(item.seller))}
        </span>
        <span className="min-w-0">
          <b>{personName(item.seller)}</b>{' '}
          <span className="text-muted">
            · {t('admin.review.sellerSince', { since: formatMonthYear(item.seller.since) })} ·{' '}
            {t('admin.review.sales', { count: item.seller.sales })}
          </span>
          {item.seller.name && <span className="block truncate text-muted">{item.seller.email}</span>}
        </span>
      </div>

      <dl>
        <Fact label={t('auction.spec.vin')}>
          <span className="font-mono">{c.vin}</span>
        </Fact>
        <Fact label={t('auction.spec.year')}>{c.year}</Fact>
        <Fact label={t('auction.spec.mileage')}>{t('specs.km', { km: c.mileageKm.toLocaleString('en-US') })}</Fact>
        <Fact label={t('auction.spec.engine')}>
          {c.fuel === 'electric'
            ? t('specs.engineElectric', { hp: c.powerHp })
            : t('specs.engineValue', { cc: c.engineCc, hp: c.powerHp, fuel: t(`vehicle.fuel.${c.fuel}` as MessageKey) })}
        </Fact>
        <Fact label={t('auction.spec.gearbox')}>
          {t(`vehicle.gearbox.${c.gearbox}` as MessageKey)} · {t(`vehicle.drivetrain.${c.drivetrain}` as MessageKey)}
        </Fact>
        <Fact label={t('auction.spec.body')}>
          {t(`vehicle.body.${c.body}` as MessageKey)} · {t(`vehicle.color.${c.color}` as MessageKey)}
        </Fact>
        <Fact label={t('admin.review.location')}>{formatLocation(c.region, c.sector)}</Fact>
        <Fact label={t('admin.review.startPrice')}>
          {formatAmount({ amountMinor: item.startPrice, currency: item.currency })}
          {item.currency !== 'EUR' && <span className="font-normal text-muted"> ≈ {formatEur(item.startPriceEur)}</span>}
        </Fact>
        <Fact label={t('admin.review.reserve')}>
          {item.reserve > 0 ? formatAmount({ amountMinor: item.reserve, currency: item.currency }) : t('listing.noReserve')}
        </Fact>
        {item.buyNow > 0 && (
          <Fact label={t('admin.review.buyNow')}>{formatAmount({ amountMinor: item.buyNow, currency: item.currency })}</Fact>
        )}
        <Fact label={t('admin.review.window')}>
          {item.startsAt && item.endsAt
            ? t('admin.review.windowValue', {
                start: formatDateTime(item.startsAt),
                count: Math.round((Date.parse(item.endsAt) - Date.parse(item.startsAt)) / 86_400_000),
              })
            : t('admin.review.windowDefault')}
        </Fact>
      </dl>

      {item.description && (
        <div>
          <SectionTitle>{t('sell.description')}</SectionTitle>
          <p className="text-sm whitespace-pre-wrap text-ink-2">{item.description}</p>
        </div>
      )}

      <div>
        <SectionTitle>{t('admin.review.checks')}</SectionTitle>
        <ul>
          {item.checks.map((check) => (
            <li key={check.name} className="flex items-center gap-2.5 py-1.5 text-sm">
              <span
                aria-hidden
                className={cn(
                  'flex size-5.5 flex-none items-center justify-center rounded-full text-[12px] font-extrabold',
                  check.ok ? 'bg-accent-soft text-accent' : 'bg-ink text-white',
                )}
              >
                {check.ok ? '✓' : '!'}
              </span>
              <span className="sr-only">{t(check.ok ? 'admin.review.checkPassed' : 'admin.review.checkFailed')}: </span>
              {t(CHECK_LABELS[check.name])}
            </li>
          ))}
        </ul>
      </div>

      {needsWindow && (
        <div className="grid gap-3 border-t border-line pt-3 md:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="approve-start">{t('admin.review.newStart')}</Label>
            <Input id="approve-start" type="datetime-local" value={start} onChange={(e) => setStart(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="approve-days">{t('sell.durationLabel')}</Label>
            <NativeSelect id="approve-days" value={days} onChange={(e) => setDays(Number(e.target.value))}>
              {DURATIONS.map((d) => (
                <option key={d} value={d}>
                  {t('timer.days', { count: d })}
                </option>
              ))}
            </NativeSelect>
          </div>
        </div>
      )}

      <form onSubmit={(e) => void onReject(e)} className="flex flex-col gap-4">
        {fixing && (
          <div className="flex flex-col gap-2.5 border-t border-line pt-3">
            <p className="text-sm font-bold" id="fix-reasons">
              {t('admin.review.whatToFix')}
            </p>
            <div role="group" aria-labelledby="fix-reasons" className="flex flex-wrap gap-2">
              {REASONS.map((r) => {
                const on = reasons.includes(r)
                return (
                  <button
                    key={r}
                    type="button"
                    aria-pressed={on}
                    onClick={() => toggleReason(r)}
                    className={cn(
                      'h-11 cursor-pointer rounded-full border px-3.5 text-[13px] font-semibold',
                      on ? 'border-ink bg-ink text-white' : 'border-line-strong bg-bg text-ink-2',
                    )}
                  >
                    {t(r)}
                  </button>
                )
              })}
            </div>
            <Label htmlFor="fix-message">{t('admin.review.messageToSeller')}</Label>
            <Textarea
              id="fix-message"
              rows={3}
              maxLength={MAX_REASON - 120}
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              placeholder={t('admin.review.messagePlaceholder')}
            />
          </div>
        )}
        {error && (
          <p role="alert" className="text-sm font-semibold text-error">
            {error}
          </p>
        )}
        <div className="flex flex-wrap gap-2.5">
          <Button type="button" className="h-12.5 min-w-35 flex-1 font-bold" disabled={approving || rejecting} onClick={() => void onApprove()}>
            {t('admin.review.approve')}
          </Button>
          {fixing ? (
            <Button type="submit" variant="outline" className="h-12.5 min-w-35 flex-1 font-bold" disabled={approving || rejecting}>
              {t('admin.review.send')}
            </Button>
          ) : (
            <Button type="button" variant="outline" className="h-12.5 min-w-35 flex-1 font-bold" onClick={() => setFixing(true)}>
              {t('admin.review.requestChanges')}
            </Button>
          )}
        </div>
      </form>
    </article>
  )
}
