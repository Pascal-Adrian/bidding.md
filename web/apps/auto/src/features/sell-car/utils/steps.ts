import type { MessageKey } from '@/lib/i18n'

// The steps in order: the draft needs a price before photos can be added (developer's decision,
// 2026-12-10), so Price comes before Photos.
export const STEPS: MessageKey[] = ['sell.step.car', 'sell.step.price', 'sell.step.photos', 'sell.step.submit']
export type StepIndex = 0 | 1 | 2 | 3

export const MIN_PHOTOS = 5
export const MAX_PHOTOS = 30

// fieldHelpId is the id of a field's error or hint line, for aria-describedby.
export const fieldHelpId = (id: string) => `${id}-help`
