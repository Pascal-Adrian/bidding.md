// errorInfo reads the error code and field messages of a failed request (ErrorResponse in
// api/openapi.yaml). Moderation errors are shown by code; request_refused carries its reason
// in message (English, from the server), which is shown as it is.
export function errorInfo(error: unknown): { code?: string; message?: string; fields?: Record<string, string> } {
  if (typeof error !== 'object' || error === null || !('data' in error)) {
    return {}
  }
  const data = error.data as { error?: { code?: string; message?: string; fields?: Record<string, string> } } | undefined
  return data?.error ?? {}
}
