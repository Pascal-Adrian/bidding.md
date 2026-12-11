import { useNavigate } from 'react-router'
import { useDispatch } from 'react-redux'
import { baseApi } from '@bidding/api/base-api'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { AppShell } from '@/components/layout/app-shell'
import { AccountPage } from '@/features/account/components/account-page'
import { useLogoutMutation } from '@/features/auth/api/auth-api'

// AccountRoute is /account (behind RequireAuth): My account. Log out comes from the auth
// feature; after deleting the account the whole API cache is dropped (it belonged to the
// deleted user) and the visitor goes home.
export function AccountRoute() {
  const navigate = useNavigate()
  const dispatch = useDispatch()
  const [logout] = useLogoutMutation()
  const { account, hasUnread } = useHeaderParts()

  return (
    <AppShell account={account} hasUnread={hasUnread} activeNav="account">
      <AccountPage
        onLogOut={() => void logout().then(() => navigate('/'))}
        onDeleted={() => {
          dispatch(baseApi.util.resetApiState())
          void navigate('/')
        }}
      />
    </AppShell>
  )
}
