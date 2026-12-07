import type { FetchBaseQueryError } from '@reduxjs/toolkit/query'
import type { SerializedError } from '@reduxjs/toolkit'
import type { ApiErrorCode, ApiErrorResponse } from '@/features/auth/types/user'

// apiErrorCode reads the stable error code from a failed RTK Query request
// (ErrorResponse in api/openapi.yaml). Network failures and answers without a
// JSON body give undefined.
export function apiErrorCode(error: FetchBaseQueryError | SerializedError | undefined): ApiErrorCode | undefined {
  if (!error || !('status' in error)) return undefined
  const data = error.data as Partial<ApiErrorResponse> | undefined
  return data?.error?.code
}
