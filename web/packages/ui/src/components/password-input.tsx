// Project primitive (no shadcn equivalent): the Input primitive with a show/hide
// button, per docs/design.md §4 Forms.
import { useState, type ComponentProps } from 'react'
import { Eye, EyeOff } from 'lucide-react'

import { cn } from '../lib/utils'
import { Input } from './input'

type PasswordInputProps = Omit<ComponentProps<'input'>, 'type'> & {
  // Labels come from the app's locale file; packages/ui has no strings of its own.
  showLabel: string
  hideLabel: string
}

// A 44 px eye button sits inside the input on the right and toggles the type
// between password and text.
function PasswordInput({ className, showLabel, hideLabel, ...props }: PasswordInputProps) {
  const [visible, setVisible] = useState(false)

  return (
    <div className="relative">
      <Input type={visible ? 'text' : 'password'} className={cn('pr-13', className)} {...props} />
      <button
        type="button"
        onClick={() => setVisible(!visible)}
        aria-label={visible ? hideLabel : showLabel}
        aria-pressed={visible}
        className="absolute top-0.75 right-0.75 flex size-11 cursor-pointer items-center justify-center rounded-xl text-muted outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40"
      >
        {visible ? <EyeOff className="size-5" aria-hidden /> : <Eye className="size-5" aria-hidden />}
      </button>
    </div>
  )
}

export { PasswordInput }
