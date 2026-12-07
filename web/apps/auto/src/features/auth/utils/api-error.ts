import type { ApiErrorCode, ApiErrorResponse } from '@/features/auth/types/user'

// apiErrorCode reads the stable error code from a failed RTK Query request
// (ErrorResponse in api/openapi.yaml): the mutation's error state, or what
// .unwrap() threw. Network failures and answers without a JSON body give undefined.
export function apiErrorCode(error: unknown): ApiErrorCode | undefined {
  if (typeof error !== 'object' || error === null || !('data' in error)) return undefined
  const data = error.data as Partial<ApiErrorResponse> | undefined
  return data?.error?.code
}
