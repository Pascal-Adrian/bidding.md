import { useState } from 'react'
import { Car } from 'lucide-react'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@bidding/ui/components/dialog'
import { cn } from '@bidding/ui/lib/utils'
import type { Photo } from '@/features/auction/types/auction'
import { t } from '@/lib/i18n'

type GalleryProps = { photos: Photo[]; title: string }

// Gallery (docs/design.md §4 Auction page — gallery):
//   phone   — the photos edge to edge, swiped sideways (CSS scroll-snap), with a "3/42" counter;
//   tablet  — a 320 px main photo over a row of 3 thumbnails and a dark "+N photos" tile;
//   desktop — one large photo (2×2) and 4 small tiles, the last a dark "All N photos" tile.
// The dark tile opens every photo in a dialog.
export function Gallery({ photos, title }: GalleryProps) {
  const [index, setIndex] = useState(0)
  const [allOpen, setAllOpen] = useState(false)

  return (
    <>
      <div className="relative md:hidden">
        <div
          className="flex h-72.5 snap-x snap-mandatory overflow-x-auto bg-placeholder [scrollbar-width:none]"
          onScroll={(e) => {
            const row = e.currentTarget
            setIndex(Math.round(row.scrollLeft / Math.max(row.clientWidth, 1)))
          }}
          aria-label={t('auction.gallery', { title })}
          role="region"
          tabIndex={0}
        >
          {photos.length === 0 && <NoPhoto />}
          {photos.map((p, i) => (
            <img
              key={p.url}
              src={p.url}
              alt={t('auction.photo', { n: i + 1, total: photos.length })}
              loading={i === 0 ? 'eager' : 'lazy'}
              className="h-full w-full flex-none snap-center object-cover"
            />
          ))}
        </div>
        {photos.length > 1 && (
          <span className="absolute right-3 bottom-3 rounded-md bg-ink px-2.25 py-0.75 font-mono text-xs text-white" aria-hidden>
            {index + 1}/{photos.length}
          </span>
        )}
      </div>

      <div className="hidden overflow-hidden rounded-[14px] md:grid md:grid-cols-4 md:grid-rows-[320px_110px] md:gap-2 lg:grid-rows-[230px_230px]">
        <Tile photo={photos[0]} alt={title} className="md:col-span-4 lg:col-span-2 lg:row-span-2" eager />
        {[1, 2, 3].map((i) => (
          <Tile key={i} photo={photos[i]} alt={t('auction.photo', { n: i + 1, total: photos.length })} />
        ))}
        <button
          type="button"
          onClick={() => setAllOpen(true)}
          disabled={photos.length === 0}
          className="cursor-pointer bg-ink font-bold text-white outline-none hover:bg-ink/90 focus-visible:ring-[3px] focus-visible:ring-accent/40 focus-visible:ring-inset disabled:cursor-default"
        >
          <span className="lg:hidden">{t('auction.morePhotos', { count: Math.max(photos.length - 4, 0) })}</span>
          <span className="hidden lg:inline">{t('auction.allPhotos', { count: photos.length })}</span>
        </button>
      </div>

      <Dialog open={allOpen} onOpenChange={setAllOpen}>
        <DialogContent closeLabel={t('auction.closePhotos')} className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription className="sr-only">{t('auction.allPhotos', { count: photos.length })}</DialogDescription>
          <div className="flex flex-col gap-2">
            {photos.map((p, i) => (
              <img
                key={p.url}
                src={p.url}
                alt={t('auction.photo', { n: i + 1, total: photos.length })}
                loading="lazy"
                width={p.width}
                height={p.height}
                className="h-auto w-full rounded-xl"
              />
            ))}
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

function Tile({ photo, alt, className, eager = false }: { photo?: Photo; alt: string; className?: string; eager?: boolean }) {
  return (
    <div className={cn('flex items-center justify-center overflow-hidden bg-placeholder', className)}>
      {photo ? (
        <img src={photo.url} alt={alt} loading={eager ? 'eager' : 'lazy'} className="size-full object-cover" />
      ) : (
        <Car className="size-10 text-muted/60" strokeWidth={1.4} aria-hidden />
      )}
    </div>
  )
}

function NoPhoto() {
  return (
    <div className="flex size-full flex-none items-center justify-center">
      <Car className="size-11 text-muted/60" strokeWidth={1.4} aria-hidden />
    </div>
  )
}
