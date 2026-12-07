import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { Check, ChevronLeft } from 'lucide-react'
import { t } from '@/lib/i18n'

type AuthLayoutProps = {
  // The top bar's link from tablet up, e.g. "No account?" + "Sign up" → /register.
  prompt: string
  linkLabel: string
  linkTo: string
  // Desktop dark panel: a headline and three checked points.
  panelTitle: string
  panelPoints: [string, string, string]
  children: ReactNode
}

// AuthLayout is the frame of the log in, sign up and reset password screens
// (docs/design.md §4 Auth screens):
//   phone   — back arrow + centred wordmark, form in one column with 16 px padding;
//   tablet  — wordmark left + prompt and link button right, form centred (max 440);
//   desktop — same top bar, form column (max 420) left, 560 px dark panel right.
export function AuthLayout({ prompt, linkLabel, linkTo, panelTitle, panelPoints, children }: AuthLayoutProps) {
  return (
    <div className="flex min-h-dvh flex-col">
      <header className="flex h-14 flex-none items-center justify-between border-b border-line px-2 md:h-17 md:px-6 lg:h-18 lg:px-8">
        <Link
          to="/"
          aria-label={t('auth.backToAuctions')}
          className="flex size-11 items-center justify-center md:hidden"
        >
          <ChevronLeft className="size-5.5" aria-hidden />
        </Link>
        <Link to="/" className="text-[19px] font-extrabold tracking-[-0.04em] md:text-[21px] lg:text-[23px]">
          auto.bidding<span className="text-accent">.md</span>
        </Link>
        <span className="size-11 md:hidden" aria-hidden />
        <div className="hidden items-center gap-3.5 text-sm text-muted md:flex">
          {prompt}
          {/* 44 px tall (the screens draw 40): docs/design.md allows no touch target below 44. */}
          <Link
            to={linkTo}
            className="flex h-11 items-center rounded-xl border border-line px-4 font-semibold text-ink hover:bg-surface"
          >
            {linkLabel}
          </Link>
        </div>
      </header>

      <div className="flex flex-1">
        <main className="flex flex-1 justify-center px-4 pt-7 pb-8 md:px-6 md:pt-18 md:pb-12 lg:px-12">
          <div className="w-full md:max-w-110 lg:max-w-105">{children}</div>
        </main>

        <aside className="hidden w-140 flex-none flex-col gap-7 bg-ink px-14 py-16 text-white lg:flex">
          <p className="text-[38px] leading-[1.08] font-extrabold tracking-[-0.03em]">{panelTitle}</p>
          <ul className="flex flex-col gap-4 text-base text-line-strong">
            {panelPoints.map((point) => (
              <li key={point} className="flex items-start gap-3">
                <span className="mt-px flex size-6 flex-none items-center justify-center rounded-full bg-accent text-white">
                  <Check className="size-3.5" strokeWidth={3} aria-hidden />
                </span>
                {point}
              </li>
            ))}
          </ul>
          {/* Photo slot from the design; a real photo is added with the listing photos. */}
          <div className="mt-auto h-75 rounded-2xl bg-[#1C2029]" aria-hidden />
        </aside>
      </div>
    </div>
  )
}
