import type { Order } from '@/features/deals/types/deal'
import type { MessageKey } from '@/lib/i18n'

// The step copy per side; step 5 is the confirmation button under the list.
export function stepKeys(role: Order['role'], n: number): { title: MessageKey; help: MessageKey } {
  return {
    title: `complete.${role}.s${n}.title` as MessageKey,
    help: `complete.${role}.s${n}.help` as MessageKey,
  }
}
