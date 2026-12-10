import { baseApi } from '@bidding/api/base-api'
import type { Rates } from '@/lib/money'

// GET /api/rates (api/openapi.yaml RatesResponse): BNM's lei per unit, as decimal strings.
export type RatesResponse = {
  date: string
  source: 'BNM'
  mdlPer: { EUR: string; USD: string; MDL: string }
  mdlRoundTo: number
}

// The rates are shared by every price on every page, so the endpoint lives with the money
// helpers instead of in one feature. A rate is only used for the approximate lei amount, so a
// float is fine here (stored money stays in integer minor units).
const ratesApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getRates: build.query<Rates, void>({
      query: () => '/rates',
      transformResponse: (r: RatesResponse): Rates => ({
        mdlPerEur: Number(r.mdlPer.EUR),
        mdlPerUsd: Number(r.mdlPer.USD),
      }),
      // The server caches them for an hour; refetching on every mount would be wasted.
      keepUnusedDataFor: 60 * 60,
    }),
  }),
})

export const { useGetRatesQuery } = ratesApi
