import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

// cn joins class names (clsx) and lets later Tailwind classes win over earlier
// conflicting ones (tailwind-merge), as in shadcn/ui.
export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}
