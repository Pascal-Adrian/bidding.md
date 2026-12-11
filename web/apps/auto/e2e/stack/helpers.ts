import { deflateSync, crc32 } from 'node:zlib'
import { expect, type APIRequestContext, type Browser, type BrowserContext, type Page, type TestInfo, devices, request } from '@playwright/test'
import en from '../../src/locales/en.json' with { type: 'json' }

// Helpers for the full-stack e2e tests: the real Go backend (serving the built app), Postgres
// and Mailpit. The backend's development hooks (/api/dev/*) stand in for what a person would do
// by hand: read the SMS code, make an admin, skip the wait for an auction's start and end.

export const MAILPIT_URL = process.env.E2E_MAILPIT_URL ?? 'http://localhost:8025'

/** A user of one test: unique email, phone and client address. */
export type Person = {
  email: string
  password: string
  phone: string // 8 digits after +373, as typed into the phone form
  ip: string // sent as X-Forwarded-For: the backend trusts it from loopback, so every person has its own rate limits
}

let counter = 0

/** person makes a new user for this run; projects and workers never share one. */
export function person(info: TestInfo, role: string): Person {
  counter++
  const tag = `${Date.now().toString(36)}${info.workerIndex}${counter}`
  return {
    email: `${role}-${tag}@e2e.example.md`,
    password: 'correct horse battery staple',
    phone: `6${String(Math.floor(Math.random() * 10_000_000)).padStart(7, '0')}`,
    ip: `10.${info.workerIndex % 250}.${counter % 250}.${Math.floor(Math.random() * 250) + 1}`,
  }
}

/** newContext opens a browser context with the project's device (phone or desktop) for one person. */
export async function newContext(browser: Browser, info: TestInfo, who: Person): Promise<BrowserContext> {
  const device = info.project.name === 'mobile' ? devices['Pixel 7'] : devices['Desktop Chrome']
  return browser.newContext({
    ...device,
    baseURL: info.project.use.baseURL,
    extraHTTPHeaders: { 'X-Forwarded-For': who.ip },
  })
}

/** api is a request context (no browser) for one person. */
export function api(info: TestInfo, who: Person): Promise<APIRequestContext> {
  return request.newContext({ baseURL: info.project.use.baseURL, extraHTTPHeaders: { 'X-Forwarded-For': who.ip } })
}

/** registerInBrowser signs up through the UI: account → phone + SMS code → email code. */
export async function registerInBrowser(page: Page, who: Person): Promise<void> {
  await page.goto('/register')
  await page.getByLabel(en['auth.email']).fill(who.email)
  await page.getByLabel(en['auth.password'], { exact: true }).fill(who.password)
  await page.getByRole('checkbox').check()
  await page.getByRole('button', { name: en['register.submit'] }).click()

  await page.getByLabel(en['phone.label']).fill(who.phone)
  await page.getByRole('button', { name: en['phone.submit'] }).click()
  await page.getByLabel(en['register.phoneCode.label']).fill(await smsCode(page.request, `+373${who.phone}`))
  await page.getByRole('button', { name: en['code.submit'] }).click()

  await page.getByLabel(en['register.email.label']).fill(await emailCode(who.email))
  await page.getByRole('button', { name: en['code.submit'] }).click()
  await expect(page.getByRole('heading', { name: en['register.done.title'] })).toBeVisible()
}

/** smsCode reads the last SMS sent to the number through the development hook. */
export async function smsCode(req: APIRequestContext, phone: string): Promise<string> {
  let text = ''
  await expect(async () => {
    const res = await req.get(`/api/dev/sms/latest?phone=${encodeURIComponent(phone)}`)
    expect(res.ok()).toBe(true)
    text = ((await res.json()) as { text: string }).text
  }).toPass({ timeout: 10_000 })
  return sixDigits(text)
}

type MailpitSearch = { messages: { ID: string; Snippet: string }[] }

/** emailCode reads the newest verification email to the address from Mailpit's API. */
export async function emailCode(to: string): Promise<string> {
  const mailpit = await request.newContext({ baseURL: MAILPIT_URL })
  try {
    let snippet = ''
    await expect(async () => {
      const res = await mailpit.get(`/api/v1/search?query=${encodeURIComponent(`to:"${to}"`)}`)
      expect(res.ok()).toBe(true)
      const { messages } = (await res.json()) as MailpitSearch
      expect(messages.length).toBeGreaterThan(0)
      snippet = messages[0].Snippet // newest first
    }).toPass({ timeout: 15_000 })
    return sixDigits(snippet)
  } finally {
    await mailpit.dispose()
  }
}

function sixDigits(text: string): string {
  const code = /\b(\d{6})\b/.exec(text)?.[1]
  if (!code) throw new Error(`no 6-digit code in ${JSON.stringify(text)}`)
  return code
}

/** makeAdmin registers a user through the API and makes it an admin (development hook). */
export async function makeAdmin(info: TestInfo, who: Person): Promise<APIRequestContext> {
  const ctx = await api(info, who)
  const res = await ctx.post('/api/auth/register', { data: { email: who.email, password: who.password } })
  expect(res.status(), await res.text()).toBe(201)
  const grant = await ctx.post('/api/dev/users/admin', { data: { email: who.email } })
  expect(grant.status(), await grant.text()).toBe(204)
  return ctx // its cookie jar holds the session
}

/** fastForward moves the auction's next deadline to now (development hook) and returns the new state. */
export async function fastForward(req: APIRequestContext, auctionId: string): Promise<string> {
  const res = await req.post(`/api/dev/auctions/${auctionId}/fast-forward`)
  expect(res.ok(), await res.text()).toBe(true)
  return ((await res.json()) as { state: string }).state
}

/**
 * photo makes a PNG of one colour, big enough for the listing rules (shorter side ≥ 480 px).
 * Written by hand with node:zlib so the tests need no image files or libraries.
 */
export function photo(n: number): { name: string; mimeType: string; buffer: Buffer } {
  const width = 640
  const height = 480
  const [r, g, b] = [(n * 53) % 256, (n * 97 + 40) % 256, (n * 151 + 80) % 256]
  const row = Buffer.alloc(1 + width * 3) // filter byte 0, then RGB
  for (let x = 0; x < width; x++) row.set([r, g, b], 1 + x * 3)
  const pixels = Buffer.concat(Array.from({ length: height }, () => row))

  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4)
    len.writeUInt32BE(data.length)
    const body = Buffer.concat([Buffer.from(type, 'ascii'), data])
    const crc = Buffer.alloc(4)
    crc.writeUInt32BE(crc32(body))
    return Buffer.concat([len, body, crc])
  }
  const header = Buffer.alloc(13)
  header.writeUInt32BE(width, 0)
  header.writeUInt32BE(height, 4)
  header.set([8, 2, 0, 0, 0], 8) // 8-bit depth, truecolour, default compression/filter, no interlace

  const png = Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', header),
    chunk('IDAT', deflateSync(pixels)),
    chunk('IEND', Buffer.alloc(0)),
  ])
  return { name: `car-${n}.png`, mimeType: 'image/png', buffer: png }
}
