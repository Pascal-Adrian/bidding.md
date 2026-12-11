// The admin page's tabs, in order; ?tab= in the URL (queue by default).
export const ADMIN_TABS = ['queue', 'deals', 'users', 'log'] as const

export type AdminTab = (typeof ADMIN_TABS)[number]
