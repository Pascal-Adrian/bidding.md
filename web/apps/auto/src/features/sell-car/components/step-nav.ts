// StepNav is what the sell page gives every step: its starting values, a callback for every
// change (preview, Back), and the footer's actions with the page's save state.
export type StepNav<V> = {
  defaultValues: V
  onValues: (values: V) => void
  // False while the draft can't be stored yet (a new listing before the price step).
  canSaveDraft: boolean
  onSaveDraft: (values: V) => void
  onContinue: (values: V) => void
  onBack?: () => void
  busy: boolean
  status?: string
  error?: string
}
