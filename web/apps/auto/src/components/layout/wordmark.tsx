import { cn } from '@bidding/ui/lib/utils'

// The logo is the brand name itself (docs/design.md §2): "auto.bidding" + ".md" in accent,
// Onest 800, letter-spacing −0.04em. It is a name, not copy, so it is not in en.json.
// onDark: on an ink background (the admin header) ".md" is the lighter accent-on-dark.
export function Wordmark({ className, onDark = false }: { className?: string; onDark?: boolean }) {
  return (
    <span className={cn('font-extrabold tracking-[-0.04em] whitespace-nowrap', className)}>
      auto.bidding<span className={onDark ? 'text-accent-on-dark' : 'text-accent'}>.md</span>
    </span>
  )
}
