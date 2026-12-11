import type { ReactNode } from 'react'
import { Label } from '@bidding/ui/components/label'
import { cn } from '@bidding/ui/lib/utils'
import { fieldHelpId } from '@/features/sell-car/utils/steps'

type FieldProps = {
  id: string
  label: string
  error?: string
  hint?: string
  className?: string
  children: ReactNode
}

// Field is one labelled control of the sell form: label above, the field's own error under it
// (a long form needs it next to the field, not in one line at the top), then an optional hint.
// The control gets id, aria-invalid and aria-describedby={fieldHelpId(id)} from the caller.
export function Field({ id, label, error, hint, className, children }: FieldProps) {
  return (
    <div className={cn('flex flex-col gap-1.5', className)}>
      <Label htmlFor={id}>{label}</Label>
      {children}
      {(error || hint) && (
        <p id={fieldHelpId(id)} className={cn('text-[13px]', error ? 'font-semibold text-error' : 'text-muted')}>
          {error ?? hint}
        </p>
      )}
    </div>
  )
}
