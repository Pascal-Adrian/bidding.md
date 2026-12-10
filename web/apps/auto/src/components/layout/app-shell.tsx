import type { ReactNode } from 'react'
import { BottomNav, type NavItem } from '@/components/layout/bottom-nav'
import { Header, type HeaderProps } from '@/components/layout/header'

type AppShellProps = HeaderProps & {
  // Highlighted bottom-nav item (phone).
  activeNav?: NavItem
  children: ReactNode
}

// AppShell is the frame of the signed-in-or-not app pages: the header on every breakpoint and
// the bottom nav on phone. Pages pass the parts that come from features (account, tabs,
// filters), so this shared component never imports a feature.
export function AppShell({ activeNav, children, ...header }: AppShellProps) {
  return (
    <div className="flex min-h-dvh flex-col">
      <Header {...header} />
      {/* Bottom padding keeps the end of the page above the fixed bottom nav on phone. */}
      <main className="mx-auto w-full max-w-320 flex-1 px-4 pt-4 pb-[calc(5.5rem+env(safe-area-inset-bottom))] md:px-6 md:pt-6 md:pb-10 lg:px-8 lg:pb-12">
        {children}
      </main>
      <BottomNav active={activeNav} />
    </div>
  )
}
