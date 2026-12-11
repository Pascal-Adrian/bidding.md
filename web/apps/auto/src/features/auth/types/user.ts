// Mirrors the User, RegisterRequest, LoginRequest and ErrorResponse schemas in
// api/openapi.yaml (/api/auth/*). Hand-written; there is no codegen.
export type Role = 'user' | 'admin'

export type User = {
  id: string
  email: string
  role: Role
  phone?: string // E.164, present only once the phone is verified
  emailVerified: boolean
  phoneVerified: boolean
  createdAt: string // UTC, ISO 8601
  displayName: string // set in My account; "" until then
  city: string
}

export type RegisterRequest = {
  email: string
  password: string
}

export type LoginRequest = {
  email: string
  password: string
}

export type PhoneRequest = {
  phone: string // the backend accepts +373…, 0… and spaces; the form sends +373XXXXXXXX
}

export type VerifyCodeRequest = {
  code: string // exactly 6 digits
}

export type PasswordResetCodeRequest = {
  email: string
}

export type ResetPasswordRequest = {
  email: string
  code: string // the 6 digits from the email
  password: string // the new password
}

export type ApiErrorCode =
  | 'bad_request'
  | 'validation_failed'
  | 'email_taken'
  | 'phone_taken'
  | 'invalid_credentials'
  | 'invalid_code'
  | 'already_verified'
  | 'unauthenticated'
  | 'forbidden'
  | 'rate_limited'
  | 'internal'

export type ApiErrorResponse = {
  error: {
    code: ApiErrorCode
    message: string
    fields?: Record<string, string> // only for validation_failed
  }
}
