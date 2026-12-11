import { defineConfig, devices } from '@playwright/test'

const port = 5173
const baseURL = `http://localhost:${port}`

// e2e tests run against the Vite dev server. The Go backend is not needed:
// specs mock /api with page.route, so they stay fast and deterministic.
export default defineConfig({
  testDir: './e2e',
  testIgnore: 'stack/**', // the full-stack tests have their own config (playwright.stack.config.ts)
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL,
    trace: 'on-first-retry',
  },
  // Mobile first: check the phone layout and the desktop layout.
  projects: [
    { name: 'mobile', use: { ...devices['Pixel 7'] } },
    { name: 'desktop', use: { ...devices['Desktop Chrome'] } },
  ],
  webServer: {
    command: `pnpm exec vite --port ${port} --strictPort`,
    url: baseURL,
    reuseExistingServer: !process.env.CI,
  },
})
