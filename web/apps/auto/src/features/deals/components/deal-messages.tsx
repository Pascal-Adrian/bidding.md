import { useState, type FormEvent } from 'react'
import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { Textarea } from '@bidding/ui/components/textarea'
import { cn } from '@bidding/ui/lib/utils'
import { useGetThreadQuery, useReportMessageMutation, useSendMessageMutation } from '@/features/deals/api/deals-api'
import type { ThreadMessage } from '@/features/deals/types/deal'
import { formatTime } from '@/features/deals/utils/format'
import { t } from '@/lib/i18n'

const MAX_MESSAGE = 2000

// DealMessages (docs/design.md §4 Completing the sale → Messages): the buyer–seller thread.
// Mine on the right (accent), the other side's on the left (surface) with "Report", moderator
// notes centred. New messages arrive live (the getThread cache listens on thread:<id>).
export function DealMessages({ threadId }: { threadId: string }) {
  const { data: thread, isLoading, isError } = useGetThreadQuery(threadId)
  const [send, { isLoading: sending, isError: sendFailed }] = useSendMessageMutation()
  const [report] = useReportMessageMutation()
  const [draft, setDraft] = useState('')
  // Reports aren't sent back by the API, so the page remembers its own.
  const [reported, setReported] = useState<Set<string>>(new Set())

  if (isLoading) {
    return <Skeleton className="h-40 w-full" aria-hidden />
  }
  if (isError || !thread) {
    return <p className="text-muted">{t('complete.messagesError')}</p>
  }

  const closed = Boolean(thread.closedAt)
  const body = draft.trim()

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!body) {
      return
    }
    try {
      await send({ threadId, body }).unwrap()
      setDraft('')
    } catch {
      // the error line below the composer says so; the draft stays
    }
  }

  const onReport = async (m: ThreadMessage) => {
    try {
      await report({ threadId, messageId: m.id, reason: t('complete.reportReason') }).unwrap()
      setReported((s) => new Set(s).add(m.id))
    } catch {
      // nothing changes; the button stays for another try
    }
  }

  return (
    <div>
      <p className="pb-3 text-sm text-muted">{t('complete.messagesNote')}</p>
      <ol aria-label={t('complete.messages')} className="flex flex-col gap-3">
        {thread.messages.map((m) => {
          if (m.authorRole === 'moderator') {
            return (
              <li key={m.id} className="self-center rounded-full bg-surface px-3.5 py-1.5 text-center text-[13px] text-ink-2">
                <span className="font-bold">{t('complete.moderator')}:</span> {m.body}
              </li>
            )
          }
          const mine = m.authorRole === thread.role
          const isReported = reported.has(m.id)
          return (
            <li key={m.id} className={cn('flex max-w-[82%] flex-col gap-0.75', mine ? 'items-end self-end' : 'items-start self-start')}>
              <p
                className={cn(
                  'rounded-[14px] px-3 py-2.5 text-[15px] leading-snug whitespace-pre-wrap break-words',
                  mine ? 'rounded-br-sm bg-accent text-white' : 'rounded-bl-sm bg-surface text-ink',
                  isReported && 'outline-2 outline-ink',
                )}
              >
                {m.body}
              </p>
              <span className="text-[12px] text-muted">
                {formatTime(new Date(m.createdAt))}
                {!mine && !closed && (
                  <>
                    {' · '}
                    {isReported ? (
                      <span role="status">{t('complete.reported')}</span>
                    ) : (
                      <button type="button" className="font-semibold text-ink-2 underline-offset-2 hover:underline" onClick={() => void onReport(m)}>
                        {t('complete.report')}
                      </button>
                    )}
                  </>
                )}
              </span>
            </li>
          )
        })}
      </ol>

      {closed ? (
        <p className="pt-4 text-sm text-muted">{t('complete.threadClosed')}</p>
      ) : (
        <form onSubmit={(e) => void onSubmit(e)} className="flex items-end gap-2 pt-4">
          <label htmlFor="deal-message" className="sr-only">
            {t('complete.writeMessage')}
          </label>
          <Textarea
            id="deal-message"
            rows={1}
            maxLength={MAX_MESSAGE}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder={t('complete.writeMessage')}
            className="min-h-11 flex-1"
          />
          <Button type="submit" disabled={!body || sending}>
            {t('complete.send')}
          </Button>
        </form>
      )}
      {sendFailed && (
        <p role="alert" className="pt-2 text-sm font-semibold text-error">
          {t('complete.sendFailed')}
        </p>
      )}
    </div>
  )
}
