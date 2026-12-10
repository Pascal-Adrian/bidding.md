import { baseApi } from '@bidding/api/base-api'
import type { CarListing, CarListingRequest, DecodedVin, ListingPhoto } from '@/features/sell-car/types/listing'

// The seller's listing endpoints (api/openapi.yaml, tag listings). One cache entry per listing
// (tag Listing:<id>); every change refetches it, so the photos and the status stay true.
const sellApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    getListing: build.query<CarListing, string>({
      query: (id) => `/listings/${id}`,
      providesTags: (_r, _e, id) => [{ type: 'Listing', id }],
    }),
    createListing: build.mutation<CarListing, CarListingRequest>({
      query: (body) => ({ url: '/listings', method: 'POST', body }),
      // The form moves to /sell/<id> next: fill that entry, so the page doesn't load it again.
      async onQueryStarted(_req, { dispatch, queryFulfilled }) {
        const { data } = await queryFulfilled
        await dispatch(sellApi.util.upsertQueryData('getListing', data.id, data))
      },
    }),
    updateListing: build.mutation<CarListing, { id: string; body: CarListingRequest }>({
      query: ({ id, body }) => ({ url: `/listings/${id}`, method: 'PUT', body }),
      async onQueryStarted({ id }, { dispatch, queryFulfilled }) {
        const { data } = await queryFulfilled
        dispatch(sellApi.util.updateQueryData('getListing', id, () => data))
      },
    }),
    uploadPhoto: build.mutation<ListingPhoto, { id: string; file: File }>({
      query: ({ id, file }) => {
        const body = new FormData()
        body.append('photo', file)
        return { url: `/listings/${id}/photos`, method: 'POST', body }
      },
      invalidatesTags: (_r, _e, { id }) => [{ type: 'Listing', id }],
    }),
    deletePhoto: build.mutation<void, { id: string; photoId: string }>({
      query: ({ id, photoId }) => ({ url: `/listings/${id}/photos/${photoId}`, method: 'DELETE' }),
      invalidatesTags: (_r, _e, { id }) => [{ type: 'Listing', id }],
    }),
    reorderPhotos: build.mutation<{ photos: ListingPhoto[] }, { id: string; photoIds: string[] }>({
      query: ({ id, photoIds }) => ({ url: `/listings/${id}/photos/order`, method: 'PUT', body: { photoIds } }),
      invalidatesTags: (_r, _e, { id }) => [{ type: 'Listing', id }],
    }),
    submitListing: build.mutation<unknown, string>({
      query: (id) => ({ url: `/listings/${id}/submit`, method: 'POST' }),
      invalidatesTags: (_r, _e, id) => [{ type: 'Listing', id }],
    }),
    decodeVin: build.mutation<DecodedVin, string>({
      query: (vin) => ({ url: '/listings/vin', method: 'POST', body: { vin } }),
    }),
  }),
})

export const {
  useGetListingQuery,
  useCreateListingMutation,
  useUpdateListingMutation,
  useUploadPhotoMutation,
  useDeletePhotoMutation,
  useReorderPhotosMutation,
  useSubmitListingMutation,
  useDecodeVinMutation,
} = sellApi
