import type { CarSpecs } from '@/features/auction/types/auction'
import { t, type MessageKey } from '@/lib/i18n'

const kmFormat = new Intl.NumberFormat('en-US')

// Specs (docs/design.md §4): key/value rows, muted key and 600 value, line-soft separators;
// one column on phone and tablet, two on desktop. The VIN arrives masked from the API.
export function Specs({ car }: { car: CarSpecs }) {
  const engine =
    car.fuel === 'electric'
      ? t('specs.engineElectric', { hp: car.powerHp })
      : t('specs.engineValue', { cc: kmFormat.format(car.engineCc), hp: car.powerHp, fuel: t(`vehicle.fuel.${car.fuel}`) })

  const rows: [MessageKey, string][] = [
    ['auction.spec.make', car.make],
    ['auction.spec.model', car.model],
    ['auction.spec.year', String(car.year)],
    ['auction.spec.mileage', t('specs.km', { km: kmFormat.format(car.mileageKm) })],
    ['auction.spec.engine', engine],
    ['auction.spec.gearbox', t(`vehicle.gearbox.${car.gearbox}`)],
    ['auction.spec.drivetrain', t(`vehicle.drivetrain.${car.drivetrain}`)],
    ['auction.spec.body', car.body],
    ['auction.spec.color', t(`vehicle.color.${car.color}`)],
    ['auction.spec.steering', t(`vehicle.steering.${car.steering}`)],
    ['auction.spec.vin', car.vin],
  ]

  return (
    <section aria-labelledby="specs-title">
      <h2 id="specs-title" className="mb-1 text-[17px] font-bold md:mb-1.5 md:text-[19px]">
        {t('auction.specs')}
      </h2>
      <dl className="grid grid-cols-1 lg:grid-cols-2 lg:gap-x-10">
        {rows.map(([key, value]) => (
          <div key={key} className="flex justify-between gap-4 border-b border-line-soft py-2.25 text-sm md:py-2.5 md:text-[15px]">
            <dt className="text-muted">{t(key)}</dt>
            <dd className="text-right font-semibold">{value}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}
