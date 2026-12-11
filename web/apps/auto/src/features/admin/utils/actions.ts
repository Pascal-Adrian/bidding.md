import type { AdminDeal, ModeratorActionKind } from '@/features/admin/types/admin'
import type { MessageKey } from '@/lib/i18n'

// Suspension lengths a moderator picks from (deal actions and the users list).
export const SUSPEND_DAYS = [1, 7, 30]

export type Look = 'primary' | 'dark' | 'outline'

// One button of a deal's actions row: what it sends and how it looks.
export type ActionSpec = {
  id: string
  action: ModeratorActionKind
  label: MessageKey
  body: MessageKey // the dialog's explanation
  look: Look
  userId?: string // warn, suspend: the party
}

// actionsFor lists what the deal's auction state allows (the auction State machine refuses the
// rest anyway): the deal moves on (back out, second chance, extend, close), and either party
// can be warned or suspended at any time.
export function actionsFor(d: AdminDeal): ActionSpec[] {
  const sanctions: ActionSpec[] = [
    { id: 'warn-seller', action: 'warn', label: 'admin.action.warnSeller', body: 'admin.action.warn.body', look: 'outline', userId: d.seller.id },
    { id: 'suspend-seller', action: 'suspend', label: 'admin.action.suspendSeller', body: 'admin.action.suspend.body', look: 'dark', userId: d.seller.id },
    { id: 'warn-buyer', action: 'warn', label: 'admin.action.warnBuyer', body: 'admin.action.warn.body', look: 'outline', userId: d.buyer.id },
    { id: 'suspend-buyer', action: 'suspend', label: 'admin.action.suspendBuyer', body: 'admin.action.suspend.body', look: 'dark', userId: d.buyer.id },
  ]
  const close: ActionSpec = { id: 'close', action: 'close', label: 'admin.action.close', body: 'admin.action.close.body', look: 'outline' }
  switch (d.auctionState) {
    case 'awaiting_completion':
      return d.status === 'resolved'
        ? sanctions
        : [{ id: 'back-out', action: 'back_out', label: 'admin.action.backOut', body: 'admin.action.backOut.body', look: 'dark' }, close, ...sanctions]
    case 'buyer_backed_out':
      return [{ id: 'second-chance', action: 'second_chance', label: 'admin.action.secondChance', body: 'admin.action.secondChance.body', look: 'primary' }, close, ...sanctions]
    case 'negotiation':
      return [{ id: 'extend', action: 'extend_negotiation', label: 'admin.action.extend', body: 'admin.action.extend.body', look: 'outline' }, close, ...sanctions]
    case 'second_chance_offer':
      return [close, ...sanctions]
    default:
      return sanctions
  }
}
