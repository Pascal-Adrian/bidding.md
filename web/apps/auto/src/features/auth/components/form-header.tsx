import type { ReactNode } from 'react'

type FormHeaderProps = {
  eyebrow?: string // e.g. "Step 2 of 3 · Phone"
  title: string
  subtitle: ReactNode
}

// FormHeader is the heading block of the auth screens: optional step line,
// 30/800 title and a short ink-2 subtitle (docs/design/screens/Register).
export function FormHeader({ eyebrow, title, subtitle }: FormHeaderProps) {
  return (
    <div>
      {eyebrow && <p className="text-[13px] font-semibold text-muted">{eyebrow}</p>}
      <h1 className="mt-1 text-3xl leading-[1.1] font-extrabold tracking-[-0.03em]">{title}</h1>
      <p className="mt-2 text-ink-2">{subtitle}</p>
    </div>
  )
}
