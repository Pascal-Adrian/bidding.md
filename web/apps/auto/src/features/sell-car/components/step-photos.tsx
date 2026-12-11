import { useRef, useState, type FormEvent } from 'react'
import { ImageUp, Loader2, Star, X } from 'lucide-react'
import { cn } from '@bidding/ui/lib/utils'
import {
  useDeletePhotoMutation,
  useReorderPhotosMutation,
  useUploadPhotoMutation,
} from '@/features/sell-car/api/sell-api'
import { SellFooter } from '@/features/sell-car/components/sell-footer'
import type { ListingPhoto } from '@/features/sell-car/types/listing'
import { apiCode, apiFields } from '@/features/sell-car/utils/api-error'
import { MAX_PHOTOS, MIN_PHOTOS } from '@/features/sell-car/utils/steps'
import { t, type MessageKey } from '@/lib/i18n'


// The shots the empty slots ask for, in order (docs/design.md: "+ label" slots).
const SHOTS: MessageKey[] = ['sell.shot.front', 'sell.shot.rear', 'sell.shot.left', 'sell.shot.right', 'sell.shot.interior']

const uploadErrors: Record<string, MessageKey> = {
  too_large: 'sell.photoError.tooLarge',
  rate_limited: 'sell.photoError.rateLimited',
  not_editable: 'sell.error.notEditable',
}

type StepPhotosProps = {
  listingId: string
  photos: ListingPhoto[]
  onBack: () => void
  onSaveDraft: () => void
  onContinue: () => void
  status?: string
}

// StepPhotos is step 3. Photos go to the draft as soon as they are picked (the server strips
// their metadata and re-encodes them), so there is nothing else to save here. The first photo is
// the main one; "Make main" moves a photo to the front.
export function StepPhotos({ listingId, photos, onBack, onSaveDraft, onContinue, status }: StepPhotosProps) {
  const fileInput = useRef<HTMLInputElement>(null)
  const [uploadPhoto] = useUploadPhotoMutation()
  const [deletePhoto, { isLoading: deleting }] = useDeletePhotoMutation()
  const [reorderPhotos, { isLoading: reordering }] = useReorderPhotosMutation()
  const [pending, setPending] = useState(0)
  const [error, setError] = useState<string>()

  const count = photos.length
  const busy = pending > 0 || deleting || reordering

  async function upload(files: File[]) {
    setError(undefined)
    const room = MAX_PHOTOS - count
    if (files.length > room) setError(t('sell.photoError.tooMany', { max: MAX_PHOTOS }))
    const batch = files.slice(0, Math.max(room, 0))
    setPending(batch.length)
    // One at a time: the server appends each after the last, so the order picked is kept.
    for (const file of batch) {
      try {
        await uploadPhoto({ id: listingId, file }).unwrap()
      } catch (e) {
        const code = apiCode(e) ?? ''
        const field = apiFields(e).photo
        setError(
          code === 'validation_failed' && field
            ? t('sell.photoError.invalid', { name: file.name, reason: field })
            : t(uploadErrors[code] ?? 'sell.photoError.generic', { name: file.name }),
        )
      }
      setPending((n) => n - 1)
    }
  }

  async function makeMain(photo: ListingPhoto) {
    setError(undefined)
    const order = [photo.id, ...photos.filter((p) => p.id !== photo.id).map((p) => p.id)]
    await reorderPhotos({ id: listingId, photoIds: order })
      .unwrap()
      .catch(() => setError(t('sell.photoError.generic', { name: '' })))
  }

  async function remove(photo: ListingPhoto) {
    setError(undefined)
    await deletePhoto({ id: listingId, photoId: photo.id })
      .unwrap()
      .catch(() => setError(t('sell.photoError.generic', { name: '' })))
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    if (count >= MIN_PHOTOS) onContinue()
  }

  // Empty slots: the shots still missing, then one more "Add photo" while there is room.
  const emptyLabels = [...SHOTS.slice(count + pending), ...(count + pending < MAX_PHOTOS ? (['sell.shot.more'] as MessageKey[]) : [])]

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <div className="flex items-end justify-between gap-3">
        <div>
          <h2 className="text-xl font-extrabold">{t('sell.photos.title')}</h2>
          <p className="mt-1 text-sm text-ink-2">{t('sell.photos.subtitle')}</p>
        </div>
        <span aria-live="polite" className={cn('flex-none text-sm font-bold', count >= MIN_PHOTOS ? 'text-accent' : 'text-ink-2')}>
          {t('sell.photoCount', { count })}
        </span>
      </div>

      <ul className="grid grid-cols-3 gap-2.5 md:grid-cols-4">
        {photos.map((photo, i) => (
          <li key={photo.id} className="relative aspect-4/3 overflow-hidden rounded-[10px] bg-placeholder">
            <img src={photo.url} alt={t('sell.photoAlt', { n: i + 1 })} className="size-full object-cover" />
            {i === 0 && (
              <span className="absolute top-1.5 left-1.5 flex h-5 items-center rounded-[5px] bg-accent px-1.5 text-[11px] font-bold text-white">
                {t('sell.mainPhoto')}
              </span>
            )}
            <button
              type="button"
              onClick={() => remove(photo)}
              disabled={busy}
              aria-label={t('sell.removePhoto', { n: i + 1 })}
              className="group absolute top-0 right-0 flex size-11 cursor-pointer items-start justify-end p-1.5 outline-none disabled:cursor-default"
            >
              <span className="flex size-7 items-center justify-center rounded-full bg-ink/70 text-white group-focus-visible:ring-[3px] group-focus-visible:ring-accent/60">
                <X className="size-4" aria-hidden />
              </span>
            </button>
            {i > 0 && (
              <button
                type="button"
                onClick={() => makeMain(photo)}
                disabled={busy}
                aria-label={t('sell.makeMain', { n: i + 1 })}
                className="group absolute right-0 bottom-0 flex size-11 cursor-pointer items-end justify-end p-1.5 outline-none disabled:cursor-default"
              >
                <span className="flex size-7 items-center justify-center rounded-full bg-ink/70 text-white group-focus-visible:ring-[3px] group-focus-visible:ring-accent/60">
                  <Star className="size-4" aria-hidden />
                </span>
              </button>
            )}
          </li>
        ))}
        {Array.from({ length: pending }, (_, i) => (
          <li key={`pending-${i}`} className="flex aspect-4/3 items-center justify-center rounded-[10px] bg-placeholder text-muted">
            <Loader2 className="size-6 animate-spin" aria-hidden />
            <span className="sr-only">{t('sell.uploading')}</span>
          </li>
        ))}
        {emptyLabels.map((label) => (
          <li key={label}>
            <button
              type="button"
              onClick={() => fileInput.current?.click()}
              disabled={pending > 0}
              className="flex aspect-4/3 w-full cursor-pointer flex-col items-center justify-center gap-0.5 rounded-[10px] border-2 border-dashed border-[#C4C9D2] bg-bg text-[13px] font-semibold text-ink-2 outline-none focus-visible:border-accent disabled:cursor-default disabled:opacity-60"
            >
              <span className="text-[22px] leading-none text-accent" aria-hidden>
                +
              </span>
              {t(label)}
            </button>
          </li>
        ))}
      </ul>

      <input
        ref={fileInput}
        type="file"
        accept="image/jpeg,image/png"
        multiple
        hidden
        aria-label={t('sell.addPhotos')}
        data-testid="photo-input"
        onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          e.target.value = '' // picking the same file again fires change again
          if (files.length) void upload(files)
        }}
      />
      <p className="flex items-center gap-1.5 text-[13px] text-muted">
        <ImageUp className="size-4 flex-none" aria-hidden />
        {t('sell.photosHint')}
      </p>

      <SellFooter
        onBack={onBack}
        onSaveDraft={onSaveDraft}
        primaryLabel={t('sell.continue')}
        primaryDisabled={count < MIN_PHOTOS}
        busy={busy}
        status={status}
        error={error}
      />
    </form>
  )
}
