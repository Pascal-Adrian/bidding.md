import { expect, test } from '@playwright/test'
import en from '../src/locales/en.json' with { type: 'json' }

// Against the Vite dev server with /api mocked (page.route): fast, no backend needed. The
// full-stack flow is in e2e/stack (playwright.stack.config.ts).
test('home page loads and shows the auctions', async ({ page }) => {
  await page.route('**/api/auth/me', (route) =>
    route.fulfill({ status: 401, json: { error: { code: 'unauthenticated', message: 'log in' } } }),
  )
  await page.route('**/api/rates', (route) =>
    route.fulfill({ json: { date: '2026-12-10', source: 'BNM', mdlPer: { EUR: '20.1169', USD: '18.5060', MDL: '1' }, mdlRoundTo: 10 } }),
  )
  await page.route('**/api/search?*', (route) =>
    route.fulfill({
      json: {
        items: [
          {
            id: 'l1', auctionId: 'a1', type: 'english_auction', title: '2018 Volkswagen Passat B8 Variant',
            highlights: '2.0 TDI, DSG, one owner', region: 'chisinau', sector: 'botanica', photoUrl: null,
            status: 'live', startsAt: '2026-12-09T16:00:00Z', endsAt: '2099-12-31T16:00:00Z',
            price: 1_490_000, currency: 'EUR', priceEur: 1_490_000, priceIsBid: true, noReserve: true, watched: false,
          },
        ],
        page: 1, pageSize: 24, total: 1,
      },
    }),
  )

  await page.goto('/')

  await expect(page).toHaveTitle(/.+/)
  await expect(page.getByRole('heading', { level: 1, name: en['home.title'] })).toBeVisible()
  await expect(page.getByRole('tab', { name: en['tabs.live'] })).toBeVisible()
  await expect(page.getByText('2018 Volkswagen Passat B8 Variant')).toBeVisible()
})
