import { useState } from 'react'
import { Link } from 'react-router'
import { skipToken } from '@reduxjs/toolkit/query'
import { CircleCheck, Mail, Phone } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@bidding/ui/components/dialog'
import { Skeleton } from '@bidding/ui/components/skeleton'
import {
  useBackOutMutation,
  useConfirmOrderMutation,
  useGetDealQuery,
  useGetOrderQuery,
  useGetThreadsQuery,
  usePayFeeMutation,
} from '@/features/deals/api/deals-api'
import { Checklist } from '@/features/deals/components/checklist'
import { DealMessages } from '@/features/deals/components/deal-messages'
import { NegotiationPanel } from '@/features/deals/components/negotiation-panel'
import type { FeeProvider, Order, Thread } from '@/features/deals/types/deal'
import { formatDay } from '@/features/deals/utils/format'
import { t } from '@/lib/i18n'
import { formatAmount, formatPrice } from '@/lib/money'
import { useGetRatesQuery } from '@/lib/rates-api'

const PROVIDERS: FeeProvider[] = ['maib', 'paynet', 'mia']

// threadOf picks the auction's thread: the newest one (a second-chance buyer gets their own).
function threadOf(threads: Thread[] | undefined, auctionId: string): Thread | undefined {
  return threads?.filter((th) => th.auctionId === auctionId).sort((a, b) => b.openedAt.localeCompare(a.openedAt))[0]
}

// DealPage is /deals/:auctionId (docs/design.md §4 Completing the sale), the same page for the
// buyer and the seller. After a sale it shows the order (checkout: fee, contacts, checklist,
// confirmation); during a negotiation or a second-chance offer, the offer panel instead. The
// thread is under both.
export function DealPage({ auctionId }: { auctionId: string }) {
  const order = useGetOrderQuery(auctionId)
  // No order yet (negotiation, second-chance offer): the deal endpoint has the state.
  const noOrder = order.isError && 'status' in order.error && order.error.status === 404
  const deal = useGetDealQuery(noOrder ? auctionId : skipToken)
  const { data: threads } = useGetThreadsQuery()
  const thread = threadOf(threads, auctionId)

  if (order.isLoading || deal.isLoading) {
    return <Skeleton className="mx-auto h-96 max-w-180" aria-hidden />
  }
  if (order.data) {
    return <OrderView order={order.data} thread={thread} />
  }
  if (deal.data) {
    return (
      <Layout aside={null}>
        <NegotiationPanel deal={deal.data} />
        {thread && <MessagesSection thread={thread} />}
      </Layout>
    )
  }
  return (
    <div className="mx-auto max-w-180 py-8">
      <p className="text-ink-2">{t('complete.notFound')}</p>
      <Link to="/activity" className="font-semibold text-accent">
        {t('complete.backToActivity')}
      </Link>
    </div>
  )
}

function Layout({ aside, children }: { aside: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="mx-auto grid max-w-280 gap-8 md:grid-cols-[1fr_300px] lg:grid-cols-[minmax(0,720px)_380px] lg:justify-between">
      <div className="min-w-0 space-y-8">{children}</div>
      {aside && <aside className="space-y-5 md:sticky md:top-24 md:self-start lg:rounded-2xl lg:border lg:border-line lg:p-5">{aside}</aside>}
    </div>
  )
}

function MessagesSection({ thread }: { thread: Thread }) {
  return (
    <section id="messages" aria-labelledby="messages-title">
      <h2 id="messages-title" className="pb-2 text-lg font-extrabold">
        {t('complete.messages')}
      </h2>
      <DealMessages threadId={thread.id} />
    </section>
  )
}

function OrderView({ order, thread }: { order: Order; thread?: Thread }) {
  const { data: rates } = useGetRatesQuery()
  const seller = order.role === 'seller'
  const price = { amountMinor: order.price, currency: order.currency }
  const shown = rates ? formatPrice(price, rates) : { eur: formatAmount(price), mdl: '' }
  const open = order.status === 'awaiting_fee' || order.status === 'in_progress'

  const aside = (
    <>
      <div className="rounded-xl bg-surface p-4">
        <p className="text-[13px] font-semibold text-muted">{t('complete.finalPrice')}</p>
        <p className="text-[28px] font-extrabold tabular-nums">{shown.eur}</p>
        {shown.mdl && <p className="text-sm text-muted">{shown.mdl}</p>}
      </div>
      {open && (
        <div>
          <p className="font-bold">{t('complete.deadline', { date: formatDay(new Date(order.deadlineAt)) })}</p>
          <p className="text-sm text-muted">{t(seller ? 'complete.seller.deadlineNote' : 'complete.buyer.deadlineNote')}</p>
        </div>
      )}
      <FeeBlock order={order} />
      {order.contact && <ContactBlock contact={order.contact} />}
      {open && <Actions order={order} />}
    </>
  )

  return (
    <Layout aside={aside}>
      <header>
        <p className="text-[13px] font-bold tracking-wide text-muted uppercase">{t('complete.endedLine')}</p>
        <h1 className="pt-1 text-[26px] font-extrabold tracking-tight md:text-[32px]">
          {t(seller ? 'complete.soldTitle' : 'complete.wonTitle')}
        </h1>
        <p className="pt-1 text-ink-2">{t(seller ? 'complete.seller.lead' : 'complete.buyer.lead')}</p>
        <p className="pt-3 font-semibold">
          <Link to={`/auctions/${order.auctionId}`} className="hover:text-accent">
            {order.listingTitle}
          </Link>
        </p>
      </header>

      {order.status === 'completed' && (
        <div role="status" className="flex items-center gap-3 rounded-xl bg-accent-soft p-4 text-accent">
          <CircleCheck className="size-6 flex-none" aria-hidden />
          <div>
            <p className="font-extrabold">{t('complete.doneTitle')}</p>
            <p className="text-sm">{t('complete.doneBody')}</p>
          </div>
        </div>
      )}
      {order.status === 'cancelled' && (
        <p role="status" className="rounded-xl bg-surface p-4 text-ink-2">
          {t('complete.cancelled')}
          <RefundNote order={order} />
        </p>
      )}

      <section aria-labelledby="steps-title">
        <h2 id="steps-title" className="pb-2 text-lg font-extrabold">
          {t('complete.stepsTitle')}
        </h2>
        <Checklist order={order} disabled={!open || Boolean(order.checklist.confirmedAt)} />
      </section>

      {thread && <MessagesSection thread={thread} />}
    </Layout>
  )
}

// RefundNote tells the buyer of a closed deal that the platform fee goes back to them.
function RefundNote({ order: { fee, role } }: { order: Order }) {
  if (role !== 'buyer' || (fee.status !== 'refund_due' && fee.status !== 'refunded')) {
    return null
  }
  const amount = fee.amount !== undefined && fee.currency ? formatAmount({ amountMinor: fee.amount, currency: fee.currency }) : ''
  return (
    <span className="block pt-1 font-semibold text-ink">
      {t(fee.status === 'refunded' ? 'complete.fee.refunded' : 'complete.fee.refundDue', { amount })}
    </span>
  )
}

// FeeBlock: the buyer fee gates the contacts (ADR 0008). The buyer pays at a provider's page;
// the seller waits.
function FeeBlock({ order }: { order: Order }) {
  const [payFee, { isLoading, isError }] = usePayFeeMutation()
  const fee = order.fee
  if (fee.status === 'paid' || order.status === 'cancelled' || order.status === 'completed') {
    return null
  }
  if (order.role === 'seller') {
    return <p className="text-sm text-ink-2">{t('complete.fee.sellerWaits')}</p>
  }
  // The charged amount once there is a charge, else the EUR quote (absent without rates).
  const amount =
    fee.amount !== undefined && fee.currency
      ? formatAmount({ amountMinor: fee.amount, currency: fee.currency })
      : fee.quoteEur !== undefined
        ? formatAmount({ amountMinor: fee.quoteEur, currency: 'EUR' })
        : undefined

  const pay = async (provider: FeeProvider) => {
    try {
      const charge = await payFee({ order, provider }).unwrap()
      if (charge.redirectUrl) {
        window.location.assign(charge.redirectUrl)
      }
    } catch {
      // the error line says so
    }
  }

  return (
    <div className="space-y-2.5">
      <p className="font-bold">{amount ? t('complete.fee.title', { amount }) : t('complete.fee.titleNoAmount')}</p>
      <p className="text-sm text-muted">{t('complete.fee.body')}</p>
      {fee.status === 'pending' && fee.redirectUrl ? (
        <Button asChild className="w-full">
          <a href={fee.redirectUrl}>{t('complete.fee.continue')}</a>
        </Button>
      ) : (
        <div className="grid grid-cols-3 gap-2">
          {PROVIDERS.map((p) => (
            <Button key={p} variant="outline" disabled={isLoading} onClick={() => void pay(p)}>
              {t(`complete.fee.provider.${p}`)}
            </Button>
          ))}
        </div>
      )}
      {(isError || fee.status === 'failed') && (
        <p role="alert" className="text-sm font-semibold text-error">
          {t('complete.fee.failed')}
        </p>
      )}
    </div>
  )
}

function ContactBlock({ contact }: { contact: NonNullable<Order['contact']> }) {
  return (
    <div className="space-y-2">
      <p className="font-bold">{t(contact.role === 'seller' ? 'complete.contact.seller' : 'complete.contact.buyer')}</p>
      {contact.phone && <p className="text-sm">{contact.phone}</p>}
      <p className="text-sm break-all">{contact.email}</p>
      <div className="grid grid-cols-2 gap-2">
        {contact.phone && (
          <Button asChild variant="outline">
            <a href={`tel:${contact.phone}`}>
              <Phone className="size-4" aria-hidden />
              {t('complete.call')}
            </a>
          </Button>
        )}
        <Button asChild variant="outline">
          <a href={`mailto:${contact.email}`}>
            <Mail className="size-4" aria-hidden />
            {t('complete.email')}
          </a>
        </Button>
      </div>
      <p className="text-[13px] text-muted">{t('complete.contact.note')}</p>
    </div>
  )
}

// Actions: confirm (after the four steps), report a problem (the thread, which moderators
// read), and for the buyer the back-out link behind a confirmation dialog.
function Actions({ order }: { order: Order }) {
  const [confirm, { isLoading: confirming }] = useConfirmOrderMutation()
  const [backOut, { isLoading: backingOut }] = useBackOutMutation()
  const [askBackOut, setAskBackOut] = useState(false)
  const seller = order.role === 'seller'
  const stepsDone = order.checklist.steps.every(Boolean)
  const confirmed = Boolean(order.checklist.confirmedAt)

  return (
    <div className="space-y-2.5">
      {confirmed ? (
        <p role="status" className="text-sm font-semibold text-accent">
          {t('complete.waitingOther')}
        </p>
      ) : (
        <>
          <Button size="form" disabled={!stepsDone || confirming || order.status !== 'in_progress'} onClick={() => void confirm(order)}>
            {t(seller ? 'complete.seller.confirm' : 'complete.buyer.confirm')}
          </Button>
          {!stepsDone && <p className="text-[13px] text-muted">{t('complete.confirmHint')}</p>}
        </>
      )}
      <Button asChild variant="ghost" className="w-full">
        <a href="#messages">{t('complete.reportProblem')}</a>
      </Button>
      {!seller && !confirmed && (
        <button type="button" className="block w-full py-2 text-sm font-semibold text-error" onClick={() => setAskBackOut(true)}>
          {t('complete.buyer.backOut')}
        </button>
      )}

      <Dialog open={askBackOut} onOpenChange={setAskBackOut}>
        <DialogContent closeLabel={t('common.close')}>
          <DialogHeader>
            <DialogTitle>{t('complete.backOutTitle')}</DialogTitle>
            <DialogDescription>{t('complete.backOutBody')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAskBackOut(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={backingOut}
              onClick={() => void backOut(order).then(() => setAskBackOut(false))}
            >
              {t('complete.backOutConfirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
