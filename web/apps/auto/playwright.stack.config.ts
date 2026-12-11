import os from 'node:os'
import path from 'node:path'
import { defineConfig, devices } from '@playwright/test'

// Full-stack e2e tests (e2e/stack): the built app served by the real Go backend, with Postgres
// and Mailpit from docker compose. Run them with `make test-e2e-stack`, which starts the two
// containers and migrates the separate bidding_e2e database first. The backend runs on its own
// port, so a `make dev` backend on 8080 can keep running.
const port = 8090
const baseURL = `http://localhost:${port}`
const backend = path.resolve(import.meta.dirname, '../../../backend')
const databaseURL = process.env.E2E_DATABASE_URL ?? 'postgres://bidding:bidding@localhost:5432/bidding_e2e?sslmode=disable'

export default defineConfig({
  testDir: './e2e/stack',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL,
    trace: 'retain-on-failure',
  },
  // Mobile first: the same flow at the phone and the desktop layout.
  projects: [
    { name: 'mobile', use: { ...devices['Pixel 7'] } },
    { name: 'desktop', use: { ...devices['Desktop Chrome'] } },
  ],
  webServer: {
    // Build the app, then start the backend serving it (WEB_DIR) with the development hooks.
    command: `pnpm run build && cd ${JSON.stringify(backend)} && go run ./cmd/api`,
    url: `${baseURL}/api/health`,
    reuseExistingServer: false,
    timeout: 240_000,
    stdout: 'ignore',
    stderr: 'pipe',
    env: {
      APP_ENV: 'development',
      HTTP_ADDR: `:${port}`,
      DATABASE_URL: databaseURL,
      WEB_DIR: path.resolve(import.meta.dirname, 'dist'),
      PUBLIC_URL: baseURL,
      MEDIA_DIR: path.join(os.tmpdir(), 'bidding-e2e-media'),
      SMTP_ADDR: process.env.E2E_SMTP_ADDR ?? 'localhost:1025',
      LOG_LEVEL: 'warn',
    },
  },
})
