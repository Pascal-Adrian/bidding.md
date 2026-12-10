import { Link, useNavigate } from 'react-router'
import { ChevronLeft } from 'lucide-react'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { Wordmark } from '@/components/layout/wordmark'
import { t, type MessageKey } from '@/lib/i18n'

export type LegalDoc = 'terms' | 'privacy'

type Section = { id: string; title: MessageKey; body: MessageKey }

// Section headings and placeholders from the Legal screens. The real text comes from a
// lawyer (docs/design.md §4 Terms and privacy): never write it here.
const sections: Record<LegalDoc, Section[]> = {
  terms: ([1, 2, 3, 4, 5, 6, 7, 8] as const).map((n) => ({
    id: `t${n}`,
    title: `legal.terms.${n}.title`,
    body: `legal.terms.${n}.body`,
  })),
  privacy: ([1, 2, 3, 4, 5, 6, 7] as const).map((n) => ({
    id: `p${n}`,
    title: `legal.privacy.${n}.title`,
    body: `legal.privacy.${n}.body`,
  })),
}

const paths: Record<LegalDoc, string> = { terms: '/terms', privacy: '/privacy' }

// LegalPage is the public Terms and privacy page. Each document has its own URL (/terms,
// /privacy, linked from sign up); the segmented switch moves between them.
//   phone          — back arrow + wordmark, one column;
//   tablet/desktop — wordmark + "Have an account? Log in", sticky contents (220/280 px) + text (max 720).
export function LegalPage({ doc }: { doc: LegalDoc }) {
  const navigate = useNavigate()

  return (
    <div className="flex min-h-dvh flex-col">
      <header className="flex h-14 flex-none items-center justify-between border-b border-line px-2 md:h-17 md:px-6 lg:h-18 lg:px-8">
        <Link to="/" aria-label={t('auth.backToAuctions')} className="flex size-11 items-center justify-center md:hidden">
          <ChevronLeft className="size-5.5" aria-hidden />
        </Link>
        <Link to="/" aria-label={t('brand.home')}>
          <Wordmark className="text-[19px] md:text-[21px] lg:text-[23px]" />
        </Link>
        <span className="size-11 md:hidden" aria-hidden />
        <div className="hidden items-center gap-3.5 text-sm text-muted md:flex">
          {t('header.haveAccount')}
          <Link
            to="/login"
            className="flex h-11 items-center rounded-xl border border-line px-4 font-semibold text-ink hover:bg-surface"
          >
            {t('header.logIn')}
          </Link>
        </div>
      </header>

      <Tabs
        value={doc}
        onValueChange={(value) => navigate(paths[value as LegalDoc])}
        className="mx-auto block w-full max-w-320 flex-1 px-4 pt-5 pb-8 md:px-6 md:pt-10 md:pb-14 lg:px-8"
      >
        <div className="md:flex md:items-start md:gap-8 lg:gap-16">
          <aside className="hidden flex-none md:sticky md:top-0 md:block md:w-55 md:pt-24 lg:w-70">
            <p className="mb-1.5 ml-2.5 text-xs font-bold tracking-[.05em] text-muted uppercase">{t('legal.contents')}</p>
            <nav aria-label={t('legal.contents')} className="flex flex-col gap-0.5">
              {sections[doc].map((s) => (
                <a key={s.id} href={`#${s.id}`} className="rounded-lg px-2.5 py-2 text-sm text-ink-2 hover:bg-surface">
                  {t(s.title)}
                </a>
              ))}
            </nav>
          </aside>

          <div className="min-w-0 flex-1 md:max-w-180">
            <div className="flex flex-col items-start gap-3">
              <h1 className="text-[28px] leading-[1.1] font-extrabold tracking-[-0.03em]">{t('legal.title')}</h1>
              <TabsList aria-label={t('legal.document')}>
                <TabsTrigger value="terms">{t('legal.terms')}</TabsTrigger>
                <TabsTrigger value="privacy">{t('legal.privacy')}</TabsTrigger>
              </TabsList>
              <p className="text-[13px] text-muted">{t('legal.updated')}</p>
            </div>

            {(['terms', 'privacy'] as const).map((d) => (
              <TabsContent key={d} value={d} className="mt-2">
                {sections[d].map((s) => (
                  <section key={s.id} id={s.id} aria-labelledby={`${s.id}-title`} className="scroll-mt-4 border-b border-line-soft py-4.5">
                    <h2 id={`${s.id}-title`} className="mb-1.5 text-lg font-bold">
                      {t(s.title)}
                    </h2>
                    <p className="text-muted italic">{t(s.body)}</p>
                  </section>
                ))}
              </TabsContent>
            ))}
          </div>
        </div>
      </Tabs>
    </div>
  )
}
