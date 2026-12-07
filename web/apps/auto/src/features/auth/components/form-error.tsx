// FormError is the single error line above a form's fields (docs/design.md §4 Forms).
export function FormError({ message }: { message: string | undefined }) {
  if (!message) return null
  return (
    <p role="alert" className="text-sm font-semibold text-error">
      {message}
    </p>
  )
}
