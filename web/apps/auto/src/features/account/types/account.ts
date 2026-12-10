// Mirrors Account, NotificationPrefs and DeviceSession in api/openapi.yaml (/api/me/*).
export type NotificationPrefs = {
  outbid: boolean
  watched: boolean
  results: boolean
  news: boolean
}

export type Account = {
  id: string
  email: string
  role: 'user' | 'admin'
  phone?: string
  emailVerified: boolean
  phoneVerified: boolean
  createdAt: string
  displayName: string
  city: string
  avatarUrl?: string
  notifications: NotificationPrefs
}

export type DeviceSession = {
  id: string
  browser: string
  os: string
  kind: 'mobile' | 'tablet' | 'desktop' | ''
  ip: string
  createdAt: string
  lastSeenAt: string
  current: boolean
}

export type ProfileRequest = { displayName: string; city: string }

export type ChangePasswordRequest = { currentPassword: string; newPassword: string }

// 409 account_has_obligations: what still runs (fields hold the counts as strings).
export type Obligations = { listings: number; leadingBids: number; deals: number }
