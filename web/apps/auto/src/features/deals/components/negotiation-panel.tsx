import { useState, type FormEvent } from 'react'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'
import { useAcceptDealMutation, useDeclineDealMutation, useMakeOfferMutation } from '@/features/deals/api/deals-api'
import type { Deal } from '@/features/deals/types/deal'
import { formatDay, formatTime } from '@/features/deals/utils/format'
import { t } from '@/lib/i18n'
import { CURRENCY_SYMBOL, formatAmount } from '@/lib/money'

// NegotiationPanel: the deal before an order exists (ADR 0009). Negotiation (reserve not met,
// 72 h): either side makes or replaces the standing offer; the other side accepts or declines.
// Second-chance offer (48 h): the offered bidder accepts or declines; below the hidden reserve
// the seller must accept too. Accepting leads to the order (this page then shows checkout).
export function NegotiationPanel({ deal }: { deal: Deal }) {
  const [makeOffer, offerState] = useMakeOfferMutation()
  const [accept, acceptState] = useAcceptDealMutation()
  const [decline, declineState] = useDeclineDealMutation()
  const [amount, setAmount] = useState('')
  const money = (amountMinor: number) => formatAmount({ amountMinor, currency: deal.currency })
  const busy = offerState.isLoading || acceptState.isLoading || declineState.isLoading
  const failed = offerState.isError || acceptState.isError || declineState.isError
  const deadline = deal.deadlineAt ? new Date(deal.deadlineAt) : null
  const negotiation = deal.state === 'negotiation'
  const theirOffer = deal.offer && deal.offer.by !== deal.role
  const canAnswer = negotiation ? theirOffer : deal.state === 'second_chance_offer' && (deal.role === 'buyer' || deal.sellerMustAccept)
  const whole = Number(amount.replace(/[\s,]/g, ''))

  const onOffer = async (e: FormEvent) => {
    e.preventDefault()
    if (!Number.isInteger(whole) || whole <= 0) {
      return
    }
    try {
      await makeOffer({ auctionId: deal.auctionId, amount: whole * 100, currency: deal.currency }).unwrap()
      setAmount('')
    } catch {
      // the error line says so
    }
  }

  return (
    <section aria-labelledby="deal-title" className="space-y-4">
      <div>
        <p className="text-[13px] font-bold tracking-wide text-muted uppercase">{t('complete.endedLine')}</p>
        <h1 id="deal-title" className="pt-1 text-[26px] font-extrabold tracking-tight md:text-[32px]">
          {t(negotiation ? 'deal.negotiationTitle' : 'deal.secondChanceTitle')}
        </h1>
        <p className="pt-1 text-ink-2">
          {t(negotiation ? `deal.negotiation.${deal.role}` : `deal.secondChance.${deal.role}`, { amount: money(deal.price) })}
        </p>
        {deadline && (
          <p className="pt-1 text-sm text-muted">
            {t('deal.deadline', { date: formatDay(deadline), time: formatTime(deadline) })}
          </p>
        )}
      </div>

      {deal.offer && (
        <p className="rounded-xl bg-surface p-4">
          <span className="block text-[13px] font-semibold text-muted">
            {t(deal.offer.by === deal.role ? 'deal.yourOffer' : 'deal.theirOffer')}
          </span>
          <span className="text-2xl font-extrabold tabular-nums">{money(deal.offer.amount)}</span>
        </p>
      )}

      {canAnswer && (
        <div className="grid grid-cols-2 gap-2">
          <Button disabled={busy} onClick={() => void accept(deal.auctionId)}>
            {t('deal.accept')}
          </Button>
          <Button variant="outline" disabled={busy} onClick={() => void decline(deal.auctionId)}>
            {t('deal.decline')}
          </Button>
        </div>
      )}

      {negotiation && (
        <form onSubmit={(e) => void onOffer(e)} className="space-y-2">
          <Label htmlFor="offer-amount">{t(deal.offer ? 'deal.counterOffer' : 'deal.makeOffer')}</Label>
          <div className="flex gap-2">
            <div className="relative flex-1">
              <span className="pointer-events-none absolute top-1/2 left-3.5 -translate-y-1/2 text-muted">
                {CURRENCY_SYMBOL[deal.currency]}
              </span>
              <Input
                id="offer-amount"
                inputMode="numeric"
                value={amount}
                onChange={(e) => setAmount(e.target.value)}
                className="pl-12"
              />
            </div>
            <Button type="submit" disabled={busy || !(whole > 0)}>
              {t('deal.sendOffer')}
            </Button>
          </div>
        </form>
      )}

      {failed && (
        <p role="alert" className="text-sm font-semibold text-error">
          {t('deal.failed')}
        </p>
      )}
    </section>
  )
}
