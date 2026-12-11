import { useState, type FormEvent } from 'react'
import { Button } from '@bidding/ui/components/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@bidding/ui/components/dialog'
import { Label } from '@bidding/ui/components/label'
import { Textarea } from '@bidding/ui/components/textarea'
import { cn } from '@bidding/ui/lib/utils'
import { useTakeModeratorActionMutation } from '@/features/admin/api/admin-api'
import { SectionTitle } from '@/features/admin/components/master-detail'
import { DaysPicker } from '@/features/admin/components/days-picker'
import type { AdminDeal } from '@/features/admin/types/admin'
import { actionsFor, SUSPEND_DAYS, type ActionSpec, type Look } from '@/features/admin/utils/actions'
import { errorInfo } from '@/features/admin/utils/api-error'
import { personName } from '@/features/admin/utils/format'
import { t, type MessageKey } from '@/lib/i18n'

const MAX_NOTE = 500
const EXTEND_HOURS = 24

const looks: Record<Look, string> = {
  primary: '',
  dark: 'bg-ink hover:bg-ink/90',
  outline: '',
}

// DealActions is the actions row; each button asks in a Dialog first.
export function DealActions({ deal, moderatorId }: { deal: AdminDeal; moderatorId: string }) {
  const [open, setOpen] = useState<ActionSpec>()
  // A moderator can't act on a deal they are part of (the server refuses it too).
  if (moderatorId === deal.buyer.id || moderatorId === deal.seller.id) {
    return <p className="text-sm text-muted">{t('admin.action.ownDeal')}</p>
  }
  return (
    <div>
      <SectionTitle>{t('admin.action.title')}</SectionTitle>
      <div className="mt-2 flex flex-wrap gap-2">
        {actionsFor(deal).map((a) => (
          <Button
            key={a.id}
            variant={a.look === 'outline' ? 'outline' : 'default'}
            className={cn('px-3.5 text-sm font-bold', looks[a.look])}
            onClick={() => setOpen(a)}
          >
            {t(a.label)}
          </Button>
        ))}
      </div>
      <p className="mt-2 text-[13px] text-muted">{t('admin.action.note')}</p>
      {open && <ActionDialog key={open.id} spec={open} deal={deal} onClose={() => setOpen(undefined)} />}
    </div>
  )
}

const ERRORS: Record<string, MessageKey> = {
  no_next_bidder: 'admin.action.error.noNextBidder',
  invalid_state: 'admin.action.error.invalidState',
  not_current_buyer: 'admin.action.error.notCurrentBuyer',
}

function ActionDialog({ spec, deal, onClose }: { spec: ActionSpec; deal: AdminDeal; onClose: () => void }) {
  const [act, { isLoading }] = useTakeModeratorActionMutation()
  const [note, setNote] = useState('')
  const [days, setDays] = useState(SUSPEND_DAYS[1])
  const [error, setError] = useState('')
  const needsNote = spec.action === 'warn'
  const target = spec.userId === deal.buyer.id ? deal.buyer : deal.seller

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (needsNote && !note.trim()) {
      setError(t('admin.action.error.noteRequired'))
      return
    }
    try {
      await act({
        threadId: deal.threadId,
        action: spec.action,
        userId: spec.userId,
        days: spec.action === 'suspend' ? days : undefined,
        hours: spec.action === 'extend_negotiation' ? EXTEND_HOURS : undefined,
        note: note.trim() || undefined,
      }).unwrap()
      onClose()
    } catch (err) {
      const { code, message } = errorInfo(err)
      setError(code === 'request_refused' && message ? message : t(ERRORS[code ?? ''] ?? 'admin.actionFailed'))
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent closeLabel={t('common.close')}>
        <DialogHeader>
          <DialogTitle>{t(spec.label)}</DialogTitle>
          <DialogDescription>
            {t(spec.body, { name: spec.userId ? personName(target) : '', title: deal.title })}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={(e) => void onSubmit(e)} className="space-y-4">
          {spec.action === 'suspend' && <DaysPicker days={days} onChange={setDays} />}
          <div className="space-y-1.5">
            <Label htmlFor="action-note">{t(needsNote ? 'admin.action.warning' : 'admin.action.noteOptional')}</Label>
            <Textarea id="action-note" rows={3} maxLength={MAX_NOTE} value={note} onChange={(e) => setNote(e.target.value)} />
          </div>
          {error && (
            <p role="alert" className="text-sm font-semibold text-error">
              {error}
            </p>
          )}
          <Button type="submit" size="form" disabled={isLoading}>
            {t('admin.action.confirm')}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
