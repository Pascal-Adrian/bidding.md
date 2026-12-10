import { baseApi } from '@bidding/api/base-api'
import type {
  Account,
  ChangePasswordRequest,
  DeviceSession,
  NotificationPrefs,
  ProfileRequest,
} from '@/features/account/types/account'

// My account (/api/me/*). Every change answers with the account, which replaces the cached one;
// the header's /auth/me (tag Me) refetches for the name.
const accountApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getAccount: build.query<Account, void>({
      query: () => '/me',
      providesTags: ['Me'],
    }),
    updateProfile: build.mutation<Account, ProfileRequest>({
      query: (body) => ({ url: '/me/profile', method: 'PATCH', body }),
      invalidatesTags: ['Me'],
    }),
    setAvatar: build.mutation<Account, File>({
      query: (file) => {
        const body = new FormData()
        body.append('photo', file)
        return { url: '/me/avatar', method: 'PUT', body }
      },
      invalidatesTags: ['Me'],
    }),
    removeAvatar: build.mutation<Account, void>({
      query: () => ({ url: '/me/avatar', method: 'DELETE' }),
      invalidatesTags: ['Me'],
    }),
    // A switch flips at once; put back if the request fails.
    updateNotifications: build.mutation<Account, NotificationPrefs>({
      query: (body) => ({ url: '/me/notifications', method: 'PUT', body }),
      async onQueryStarted(prefs, { dispatch, queryFulfilled }) {
        const patch = dispatch(
          accountApi.util.updateQueryData('getAccount', undefined, (draft) => {
            draft.notifications = prefs
          }),
        )
        try {
          await queryFulfilled
        } catch {
          patch.undo()
        }
      },
    }),
    changePassword: build.mutation<void, ChangePasswordRequest>({
      query: (body) => ({ url: '/me/password', method: 'POST', body }),
      invalidatesTags: ['Sessions'],
    }),
    getSessions: build.query<DeviceSession[], void>({
      query: () => '/me/sessions',
      transformResponse: (r: { sessions: DeviceSession[] }) => r.sessions,
      providesTags: ['Sessions'],
    }),
    signOutSession: build.mutation<void, string>({
      query: (id) => ({ url: `/me/sessions/${id}`, method: 'DELETE' }),
      invalidatesTags: ['Sessions'],
    }),
    signOutOthers: build.mutation<{ signedOut: number }, void>({
      query: () => ({ url: '/me/sessions/sign-out-others', method: 'POST' }),
      invalidatesTags: ['Sessions'],
    }),
    deleteAccount: build.mutation<void, string>({
      query: (password) => ({ url: '/me', method: 'DELETE', body: { password } }),
    }),
  }),
})

export const {
  useGetAccountQuery,
  useUpdateProfileMutation,
  useSetAvatarMutation,
  useRemoveAvatarMutation,
  useUpdateNotificationsMutation,
  useChangePasswordMutation,
  useGetSessionsQuery,
  useSignOutSessionMutation,
  useSignOutOthersMutation,
  useDeleteAccountMutation,
} = accountApi
