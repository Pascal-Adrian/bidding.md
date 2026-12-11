import { Link } from 'react-router'
import { CircleCheck } from 'lucide-react'
import { t, type MessageKey } from '@/lib/i18n'

const NEXT: MessageKey[] = ['sell.next.review', 'sell.next.approved', 'sell.next.live']

// SellDone is shown after "Submit for review": what happens next, in three steps.
export function SellDone() {
  return (
    <section className="flex flex-col gap-5" aria-labelledby="sell-done">
      <CircleCheck className="size-12 text-accent" strokeWidth={1.8} aria-hidden />
      <h2 id="sell-done" className="text-[28px] leading-tight font-extrabold tracking-[-0.03em]">
        {t('sell.sentForReview')}
      </h2>
      <ol className="flex flex-col gap-3">
        {NEXT.map((key, i) => (
          <li key={key} className="flex gap-3">
            <span className="flex size-7 flex-none items-center justify-center rounded-full bg-accent-soft text-sm font-bold text-accent">{i + 1}</span>
            <span className="pt-0.5 text-ink-2">{t(key)}</span>
          </li>
        ))}
      </ol>
      <Link to="/" className="font-bold text-accent">
        {t('sell.backToAuctions')}
      </Link>
    </section>
  )
}
