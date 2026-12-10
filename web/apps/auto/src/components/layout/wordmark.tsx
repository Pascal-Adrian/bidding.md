import { cn } from '@bidding/ui/lib/utils'

// The logo is the brand name itself (docs/design.md §2): "auto.bidding" + ".md" in accent,
// Onest 800, letter-spacing −0.04em. It is a name, not copy, so it is not in en.json.
export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn('font-extrabold tracking-[-0.04em] whitespace-nowrap', className)}>
      auto.bidding<span className="text-accent">.md</span>
    </span>
  )
}
