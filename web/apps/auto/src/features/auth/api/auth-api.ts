import { baseApi } from '@bidding/api/base-api'
import type { LoginRequest, RegisterRequest, User } from '@/features/auth/types/user'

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
  }),
})

export const { useGetMeQuery, useRegisterMutation, useLoginMutation, useLogoutMutation } = authApi
