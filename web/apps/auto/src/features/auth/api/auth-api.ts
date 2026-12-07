import { baseApi } from '@bidding/api/base-api'
import type {
  LoginRequest,
  PasswordResetCodeRequest,
  PhoneRequest,
  RegisterRequest,
  ResetPasswordRequest,
  User,
  VerifyCodeRequest,
} from '@/features/auth/types/user'

const authApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    // The logged-in user, or a 401 error when there is no valid session cookie.
    getMe: build.query<User, void>({
      query: () => '/auth/me',
      providesTags: ['Me'],
    }),

    // register and login answer with the user and set the session cookie, so the
    // response goes straight into the getMe cache instead of a second request.
    register: build.mutation<User, RegisterRequest>({
      query: (body) => ({ url: '/auth/register', method: 'POST', body }),
      async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
        try {
          const { data } = await queryFulfilled
          dispatch(authApi.util.upsertQueryData('getMe', undefined, data))
        } catch {
          // A failed request is already in the mutation's error state; catching
          // here only stops it from becoming an unhandled promise rejection.
        }
      },
    }),
    login: build.mutation<User, LoginRequest>({
      query: (body) => ({ url: '/auth/login', method: 'POST', body }),
      async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
        try {
          const { data } = await queryFulfilled
          dispatch(authApi.util.upsertQueryData('getMe', undefined, data))
        } catch {
          // A failed request is already in the mutation's error state; catching
          // here only stops it from becoming an unhandled promise rejection.
        }
      },
    }),

    // logout always answers 204. Everything cached so far belonged to the old
    // session, so the whole RTK Query cache is dropped, not only getMe.
    logout: build.mutation<void, void>({
      query: () => ({ url: '/auth/logout', method: 'POST' }),
      async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
        try {
          await queryFulfilled
        } catch {
          return // a failed request is already in the mutation's error state
        }
        dispatch(authApi.util.resetApiState())
      },
    }),

    // Verification (docs: /auth/verify-*). The send endpoints answer 204; a
    // correct code answers with the updated user, which replaces getMe's data.
    sendPhoneCode: build.mutation<void, PhoneRequest>({
      query: (body) => ({ url: '/auth/verify-phone/send', method: 'POST', body }),
    }),
    verifyPhone: build.mutation<User, VerifyCodeRequest>({
      query: (body) => ({ url: '/auth/verify-phone', method: 'POST', body }),
      async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
        try {
          const { data } = await queryFulfilled
          dispatch(authApi.util.upsertQueryData('getMe', undefined, data))
        } catch {
          // shown by the form from the mutation's error state
        }
      },
    }),
    sendEmailCode: build.mutation<void, void>({
      query: () => ({ url: '/auth/verify-email/send', method: 'POST' }),
    }),
    verifyEmail: build.mutation<User, VerifyCodeRequest>({
      query: (body) => ({ url: '/auth/verify-email', method: 'POST', body }),
      async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
        try {
          const { data } = await queryFulfilled
          dispatch(authApi.util.upsertQueryData('getMe', undefined, data))
        } catch {
          // shown by the form from the mutation's error state
        }
      },
    }),

    // Password reset (no session). send always answers 204, known email or not.
    requestPasswordReset: build.mutation<void, PasswordResetCodeRequest>({
      query: (body) => ({ url: '/auth/password-reset/send', method: 'POST', body }),
    }),
    // A reset ends every session of the account and deletes this browser's cookie, so
    // whatever is cached belongs to a session that no longer exists: drop it all.
    resetPassword: build.mutation<void, ResetPasswordRequest>({
      query: (body) => ({ url: '/auth/password-reset', method: 'POST', body }),
      async onQueryStarted(_arg, { dispatch, queryFulfilled }) {
        try {
          await queryFulfilled
        } catch {
          return // a failed request is already in the mutation's error state
        }
        dispatch(authApi.util.resetApiState())
      },
    }),
  }),
})

export const {
  useGetMeQuery,
  useRegisterMutation,
  useLoginMutation,
  useLogoutMutation,
  useSendPhoneCodeMutation,
  useVerifyPhoneMutation,
  useSendEmailCodeMutation,
  useVerifyEmailMutation,
  useRequestPasswordResetMutation,
  useResetPasswordMutation,
} = authApi
