// apiError reads ErrorResponse (api/openapi.yaml) from a failed RTK Query request: the stable
// code and, for validation_failed or account_has_obligations, the fields.
export function apiError(error: unknown): { code?: string; fields: Record<string, string> } {
  if (typeof error !== 'object' || error === null || !('data' in error)) {
    return { fields: {} }
  }
  const data = error.data as { error?: { code?: string; fields?: Record<string, string> } } | undefined
  return { code: data?.error?.code, fields: data?.error?.fields ?? {} }
}
