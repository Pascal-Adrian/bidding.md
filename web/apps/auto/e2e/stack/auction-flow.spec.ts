import { expect, test } from '@playwright/test'
import en from '../../src/locales/en.json' with { type: 'json' }
import { fastForward, makeAdmin, newContext, person, photo, registerInBrowser } from './helpers.ts'

type MyCar = { listingId: string; auctionId: string | null }

// The whole MVP loop against the real stack, once per project (phone and desktop): a seller
// signs up and lists a car, an admin approves it, a buyer signs up and bids, the auction ends
// and the buyer has won. Only the waits are skipped, through the development hooks.
test('register → list a car → admin approves → bid → win', async ({ browser }, info) => {
  test.slow()
  const isPhone = info.project.name === 'mobile'
  const seller = person(info, 'seller')
  const buyer = person(info, 'buyer')

  // The seller signs up (phone and email codes) and lists a car.
  const sellerContext = await newContext(browser, info, seller)
  const sp = await sellerContext.newPage()
  await registerInBrowser(sp, seller)

  await sp.goto('/sell')
  await sp.getByLabel(en['sell.vinLabel']).fill('WVWZZZ3CZJE123456')
  await sp.getByRole('button', { name: en['sell.autofill'] }).click()
  await expect(sp.getByLabel(en['sell.field.make'])).toHaveValue('Volkswagen')
  await sp.getByLabel(en['sell.field.mileage']).fill('148000')
  await sp.getByLabel(en['sell.field.color']).selectOption('grey')
  await sp.getByLabel(en['sell.field.region']).selectOption('chisinau')
  await sp.getByLabel(en['sell.field.sector']).selectOption('botanica')
  await sp.getByLabel(en['sell.highlights']).fill('2.0 TDI, DSG, one owner')
  await sp.getByRole('button', { name: en['sell.continue'] }).click()

  await expect(sp.getByRole('heading', { name: en['sell.price.title'] })).toBeVisible()
  await sp.getByLabel(en['sell.startPrice']).fill('1000')
  await sp.getByRole('button', { name: en['sell.continue'] }).click()

  await expect(sp.getByRole('heading', { name: en['sell.photos.title'] })).toBeVisible()
  await sp.getByTestId('photo-input').setInputFiles([1, 2, 3, 4, 5].map(photo))
  await expect(sp.getByText('5 / min. 5')).toBeVisible()
  await sp.getByRole('button', { name: en['sell.continue'] }).click()

  await expect(sp.getByRole('heading', { name: en['sell.review.title'] })).toBeVisible()
  await sp.getByRole('checkbox', { name: en['sell.confirmNoReserve'] }).check()
  await sp.getByRole('button', { name: en['sell.submitForReview'] }).click()
  await expect(sp.getByRole('heading', { name: en['sell.sentForReview'] })).toBeVisible()

  const myCars = async () => ((await (await sp.request.get('/api/me/cars')).json()) as { cars: MyCar[] }).cars
  const [listed] = await myCars()

  // An admin approves it; the auction is created from ListingApproved and started now.
  const admin = await makeAdmin(info, person(info, 'admin'))
  const approved = await admin.post(`/api/admin/listings/${listed.listingId}/approve`)
  expect(approved.status(), await approved.text()).toBe(200)
  let auctionId = ''
  await expect(async () => {
    auctionId = (await myCars()).find((c) => c.listingId === listed.listingId)?.auctionId ?? ''
    expect(auctionId).not.toBe('')
  }).toPass({ timeout: 10_000 })
  expect(await fastForward(admin, auctionId)).toBe('active')

  // Link previews see the car without running JavaScript (meta injected by the Go server).
  const html = await (await admin.get(`/auctions/${auctionId}`)).text()
  expect(html).toMatch(/<meta property="og:title" content="2018 Volkswagen Passat[^"]*" \/>/)
  expect(html).toMatch(/<meta property="og:image" content="http:\/\/localhost:\d+\/media\/[^"]+" \/>/)

  // The buyer signs up and bids: the BidBar + BidSheet on a phone, the BidPanel on a desktop.
  const buyerContext = await newContext(browser, info, buyer)
  const bp = await buyerContext.newPage()
  await registerInBrowser(bp, buyer)
  await bp.goto(`/auctions/${auctionId}`)
  if (isPhone) {
    await bp.getByRole('button', { name: en['bid.place'] }).click()
    await bp.getByRole('button', { name: /^Confirm €1,000/ }).click()
  } else {
    await bp.getByLabel(en['bid.yours']).fill('1000')
    await bp.getByRole('button', { name: en['bid.place'] }).click()
  }
  await expect(bp.getByText(en['auction.highestBidder']).filter({ visible: true }).first()).toBeVisible()

  // The auction ends with the buyer's bid: no reserve, so it's sold to them.
  expect(await fastForward(admin, auctionId)).toBe('awaiting_completion')

  await bp.goto('/activity')
  const row = bp.getByRole('listitem').filter({ hasText: '2018 Volkswagen Passat' })
  await expect(row.getByText(en['activity.status.won'])).toBeVisible()
  await row.getByRole('link', { name: en['activity.action.complete'] }).click()
  await bp.waitForURL(`**/deals/${auctionId}`)
  // The order is created from AuctionWon on the event bus: reload until it's there.
  await expect(async () => {
    if (!(await bp.getByRole('heading', { name: en['complete.wonTitle'] }).isVisible())) await bp.reload()
    await expect(bp.getByRole('heading', { name: en['complete.wonTitle'] })).toBeVisible({ timeout: 2_000 })
  }).toPass({ timeout: 15_000 })

  await sp.goto(`/deals/${auctionId}`)
  await expect(sp.getByRole('heading', { name: en['complete.soldTitle'] })).toBeVisible()

  await admin.dispose()
  await sellerContext.close()
  await buyerContext.close()
})
