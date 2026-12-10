// apiCode reads the stable error code of a failed request (ErrorResponse in api/openapi.yaml),
// and apiFields its per-field messages (validation_failed). Network errors give undefined.
type ErrorBody = { error?: { code?: string; fields?: Record<string, string> } }

function body(error: unknown): ErrorBody | undefined {
  if (typeof error !== 'object' || error === null || !('data' in error)) return undefined
  return error.data as ErrorBody | undefined
}

export const apiCode = (error: unknown) => body(error)?.error?.code
export const apiFields = (error: unknown) => body(error)?.error?.fields ?? {}
