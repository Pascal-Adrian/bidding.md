// The regions of Moldova, as in backend/internal/vehicle/regions.go (same slugs and names, sorted
// by slug). Slugs go to the API (filters) and come back on listings; names are shown.
// Place names are proper nouns, so they are not in the locale file.
export type Region = { slug: string; name: string }

export const REGIONS: Region[] = [
  { slug: 'anenii-noi', name: 'Anenii Noi' },
  { slug: 'balti', name: 'Bălți' },
  { slug: 'basarabeasca', name: 'Basarabeasca' },
  { slug: 'briceni', name: 'Briceni' },
  { slug: 'cahul', name: 'Cahul' },
  { slug: 'calarasi', name: 'Călărași' },
  { slug: 'cantemir', name: 'Cantemir' },
  { slug: 'causeni', name: 'Căușeni' },
  { slug: 'chisinau', name: 'Chișinău' },
  { slug: 'cimislia', name: 'Cimișlia' },
  { slug: 'criuleni', name: 'Criuleni' },
  { slug: 'donduseni', name: 'Dondușeni' },
  { slug: 'drochia', name: 'Drochia' },
  { slug: 'dubasari', name: 'Dubăsari' },
  { slug: 'edinet', name: 'Edineț' },
  { slug: 'falesti', name: 'Fălești' },
  { slug: 'floresti', name: 'Florești' },
  { slug: 'gagauzia', name: 'Găgăuzia' },
  { slug: 'glodeni', name: 'Glodeni' },
  { slug: 'hincesti', name: 'Hîncești' },
  { slug: 'ialoveni', name: 'Ialoveni' },
  { slug: 'leova', name: 'Leova' },
  { slug: 'nisporeni', name: 'Nisporeni' },
  { slug: 'ocnita', name: 'Ocnița' },
  { slug: 'orhei', name: 'Orhei' },
  { slug: 'rezina', name: 'Rezina' },
  { slug: 'riscani', name: 'Rîșcani' },
  { slug: 'singerei', name: 'Sîngerei' },
  { slug: 'soldanesti', name: 'Șoldănești' },
  { slug: 'soroca', name: 'Soroca' },
  { slug: 'stefan-voda', name: 'Ștefan Vodă' },
  { slug: 'straseni', name: 'Strășeni' },
  { slug: 'taraclia', name: 'Taraclia' },
  { slug: 'telenesti', name: 'Telenești' },
  { slug: 'ungheni', name: 'Ungheni' },
]

export const CHISINAU_SECTORS: Region[] = [
  { slug: 'botanica', name: 'Botanica' },
  { slug: 'buiucani', name: 'Buiucani' },
  { slug: 'centru', name: 'Centru' },
  { slug: 'ciocana', name: 'Ciocana' },
  { slug: 'riscani', name: 'Râșcani' },
]

// humanize turns an unknown slug into a readable name: "stefan-voda" → "Stefan Voda".
function humanize(slug: string): string {
  return slug
    .split('-')
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ')
}

// formatLocation is the location line of a listing: "Chișinău, Botanica", "Orhei, Peresecina",
// or just the region when there is no sector. Sectors outside Chișinău are free localities, so
// their slug is made readable.
export function formatLocation(regionSlug: string, sectorSlug: string): string {
  const region = REGIONS.find((r) => r.slug === regionSlug)?.name ?? humanize(regionSlug)
  if (!sectorSlug) {
    return region
  }
  const sectors = regionSlug === 'chisinau' ? CHISINAU_SECTORS : []
  const sector = sectors.find((s) => s.slug === sectorSlug)?.name ?? humanize(sectorSlug)
  return `${region}, ${sector}`
}
