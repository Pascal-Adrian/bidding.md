import { baseApi } from '@bidding/api/base-api'
import type { HealthResponse } from '@/features/health/types/health'

const healthApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getHealth: build.query<HealthResponse, void>({
      query: () => '/health',
      providesTags: ['Health'],
    }),
  }),
})

export const { useGetHealthQuery } = healthApi
