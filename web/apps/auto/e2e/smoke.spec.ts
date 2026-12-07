import { expect, test } from '@playwright/test'
import en from '../src/locales/en.json' with { type: 'json' }

test('home page loads and shows the backend status', async ({ page }) => {
  await page.route('**/api/health', (route) => route.fulfill({ json: { status: 'ok', db: 'ok' } }))

  await page.goto('/')

  await expect(page).toHaveTitle(/.+/)
  await expect(page.getByRole('heading', { level: 1, name: en['home.title'] })).toBeVisible()
  await expect(page.getByRole('status')).toHaveText(en['health.ok'])
  await expect(page.getByRole('button', { name: en['health.recheck'] })).toBeEnabled()
})
