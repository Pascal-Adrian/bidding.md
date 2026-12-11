import { Link } from 'react-router'
import { t, type MessageKey } from '@/lib/i18n'

const BUYING: MessageKey[] = ['how.buy.1', 'how.buy.2', 'how.buy.3', 'how.buy.4']
const SELLING: MessageKey[] = ['how.sell.1', 'how.sell.2', 'how.sell.3', 'how.sell.4']
const GOOD_TO_KNOW: MessageKey[] = ['how.know.reserve', 'how.know.antiSniping', 'how.know.limit', 'how.know.cleared']

// HowItWorksPage explains the platform in short steps. docs/design.md §6 lists it as not designed
// yet, so it is built only from existing patterns: the page heading of My activity and the
// numbered steps of SellDone; one column, max 720 px on every screen.
export function HowItWorksPage() {
  return (
    <div className="mx-auto flex max-w-180 flex-col gap-8 md:pt-4">
      <header className="flex flex-col gap-2">
        <h1 className="text-[26px] font-extrabold tracking-tight md:text-[30px]">{t('how.title')}</h1>
        <p className="text-ink-2">{t('how.intro')}</p>
      </header>

      <Steps id="how-buy" title="how.buy.title" steps={BUYING} cta={{ to: '/', label: 'how.buy.cta' }} />
      <Steps id="how-sell" title="how.sell.title" steps={SELLING} cta={{ to: '/sell', label: 'how.sell.cta' }} />

      <section aria-labelledby="how-know" className="flex flex-col gap-3">
        <h2 id="how-know" className="text-xl font-extrabold tracking-[-0.02em]">
          {t('how.know.title')}
        </h2>
        <ul className="flex list-disc flex-col gap-2 pl-5 text-ink-2">
          {GOOD_TO_KNOW.map((key) => (
            <li key={key}>{t(key)}</li>
          ))}
        </ul>
      </section>
    </div>
  )
}

function Steps({ id, title, steps, cta }: { id: string; title: MessageKey; steps: MessageKey[]; cta: { to: string; label: MessageKey } }) {
  return (
    <section aria-labelledby={id} className="flex flex-col gap-4">
      <h2 id={id} className="text-xl font-extrabold tracking-[-0.02em]">
        {t(title)}
      </h2>
      <ol className="flex flex-col gap-3">
        {steps.map((key, i) => (
          <li key={key} className="flex gap-3">
            <span className="flex size-7 flex-none items-center justify-center rounded-full bg-accent-soft text-sm font-bold text-accent">
              {i + 1}
            </span>
            <span className="pt-0.5 text-ink-2">{t(key)}</span>
          </li>
        ))}
      </ol>
      <Link to={cta.to} className="flex min-h-11 items-center self-start font-bold text-accent">
        {t(cta.label)}
      </Link>
    </section>
  )
}
