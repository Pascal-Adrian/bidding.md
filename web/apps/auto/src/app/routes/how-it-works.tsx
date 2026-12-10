import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { AppShell } from '@/components/layout/app-shell'
import { HowItWorksPage } from '@/features/how-it-works/components/how-it-works-page'

// HowItWorksRoute is /how-it-works (public), linked from the desktop header.
export function HowItWorksRoute() {
  const { account, hasUnread } = useHeaderParts()
  return (
    <AppShell account={account} hasUnread={hasUnread}>
      <HowItWorksPage />
    </AppShell>
  )
}
