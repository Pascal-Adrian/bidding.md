import type { ComponentProps } from 'react'
import { Input } from '@bidding/ui/components/input'

// CodeInput is the 6-digit code field (docs/design.md §4 Forms): numeric keyboard, filled
// from the SMS/email by the browser, JetBrains Mono 30/700 with wide spacing, centred, 2 px
// accent border.
export function CodeInput(props: ComponentProps<'input'>) {
  return (
    <Input
      inputMode="numeric"
      autoComplete="one-time-code"
      maxLength={6}
      className="h-16 border-2 border-accent px-4.5 text-center font-mono text-[30px] font-bold tracking-[0.5em]"
      {...props}
    />
  )
}
