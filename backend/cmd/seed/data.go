package main

import (
	"fmt"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/catalog"
)

// seedPassword is every seeded account's password (development data only; main prints it).
const seedPassword = "bidding-seed-2026"

// adminEmail is the seeded moderator, who approves the listings.
const adminEmail = "moderator@example.md"

// person is a seeded account: verified email and phone, a display name and a city.
type person struct {
	email, name, city, phone string
	age                      time.Duration // how long ago the account was created
}

const day = 24 * time.Hour

// people: sellers and bidders. Index 0 is the moderator. Sellers also bid on other cars.
var people = []person{
	{adminEmail, "Moderator", "Chișinău", "+37369000001", 300 * day},
	{"ion.rusu@example.md", "Ion Rusu", "Chișinău", "+37369112233", 410 * day},
	{"ana.ceban@example.md", "Ana Ceban", "Chișinău", "+37379223344", 220 * day},
	{"vasile.munteanu@example.md", "Vasile Munteanu", "Bălți", "+37368334455", 180 * day},
	{"elena.popa@example.md", "Elena Popa", "Orhei", "+37360445566", 95 * day},
	{"sergiu.lungu@example.md", "Sergiu Lungu", "Cahul", "+37378556677", 260 * day},
	{"natalia.botnaru@example.md", "Natalia Botnaru", "Ungheni", "+37369667788", 140 * day},
	{"andrei.ciobanu@example.md", "Andrei Ciobanu", "Chișinău", "+37379778899", 75 * day},
	{"mihai.cojocaru@example.md", "Mihai Cojocaru", "Soroca", "+37368889900", 330 * day},
	{"dumitru.rotaru@example.md", "Dumitru Rotaru", "Comrat", "+37360990011", 50 * day},
	{"olga.moraru@example.md", "Olga Moraru", "Strășeni", "+37378101112", 120 * day},
	{"victor.sirbu@example.md", "Victor Sîrbu", "Ialoveni", "+37369121314", 64 * day},
	{"cristina.melnic@example.md", "Cristina Melnic", "Chișinău", "+37379131415", 38 * day},
	{"alexandru.turcanu@example.md", "Alexandru Țurcanu", "Hîncești", "+37368141516", 200 * day},
	{"irina.bivol@example.md", "Irina Bivol", "Edineț", "+37360151617", 27 * day},
	{"petru.gutu@example.md", "Petru Guțu", "Florești", "+37378161718", 155 * day},
	{"marin.lupu@example.md", "Marin Lupu", "Drochia", "+37369171819", 88 * day},
}

// phase is where a seeded listing ends up.
type phase int

const (
	active   phase = iota // bidding now; at is how long until it ends
	upcoming              // approved, Scheduled; at is how long until it starts
	pending               // submitted, waiting in the admin review queue
)

// lot is one seeded car listing. Prices are whole units of the currency (euros, dollars, lei).
type lot struct {
	seller   int // index in people
	typ      catalog.ListingType
	currency string
	start    int64
	reserve  int64 // reserve auctions only
	buyNow   int64 // buy-it-now only

	make, model                       string
	year, km                          int
	fuel, gearbox, drive, body, color string
	cc, hp                            int
	region, sector                    string
	highlights, description           string

	phase phase
	at    time.Duration
	bids  int // bids placed on an active auction
}

const (
	english = catalog.TypeEnglishAuction
	reserve = catalog.TypeReserveAuction
	buyNow  = catalog.TypeBuyItNow
)

// lots: 30 cars as they are sold in Moldova: mostly imported from the EU, diesel and LPG common,
// prices in EUR with a few in USD and MDL. 4 end within 3 hours, 3 later today, 12 within the
// week, 9 are upcoming and 2 wait for review.
var lots = []lot{
	// Ending soon.
	{seller: 1, typ: reserve, currency: "EUR", start: 9_500, reserve: 11_000,
		make: "Volkswagen", model: "Passat B8", year: 2016, km: 198_000, fuel: "diesel", gearbox: "automatic",
		drive: "fwd", body: "wagon", color: "grey", cc: 1968, hp: 150, region: "chisinau", sector: "botanica",
		highlights:  "2.0 TDI DSG, Highline, imported from Germany in 2021",
		description: "Imported from Germany in 2021, registered in Moldova since. Full service history at VW dealers, timing belt and DSG oil changed at 180,000 km. Adaptive cruise, heated seats, LED headlights. Two keys. Small scratch on the rear bumper.",
		phase:       active, at: 25 * time.Minute, bids: 11},
	{seller: 2, typ: english, currency: "EUR", start: 18_000,
		make: "Toyota", model: "Camry", year: 2019, km: 87_000, fuel: "hybrid", gearbox: "automatic",
		drive: "fwd", body: "sedan", color: "white", cc: 2487, hp: 218, region: "chisinau", sector: "centru",
		highlights:  "2.5 Hybrid, one owner, bought new in Moldova",
		description: "Bought new from the official dealer in Chișinău, one owner, all services at Toyota. Never in an accident. Leather, JBL audio, adaptive cruise control. Winter tyres on rims included.",
		phase:       active, at: 50 * time.Minute, bids: 9},
	{seller: 3, typ: english, currency: "EUR", start: 4_500,
		make: "Dacia", model: "Logan MCV", year: 2018, km: 156_000, fuel: "diesel", gearbox: "manual",
		drive: "fwd", body: "wagon", color: "white", cc: 1461, hp: 90, region: "balti", sector: "Centru",
		highlights:  "1.5 dCi, 4.5 l/100 km, family car",
		description: "Economical and reliable, used as a family car. Clutch replaced last year, new front brake discs. Air conditioning works. Some stone chips on the bonnet.",
		phase:       active, at: 80 * time.Minute, bids: 13},
	{seller: 7, typ: reserve, currency: "USD", start: 22_500, reserve: 27_000,
		make: "Tesla", model: "Model 3", year: 2020, km: 72_000, fuel: "electric", gearbox: "automatic",
		drive: "awd", body: "sedan", color: "blue", cc: 0, hp: 440, region: "chisinau", sector: "ciocana",
		highlights:  "Long Range AWD, Autopilot, battery 92%",
		description: "Imported from the USA in 2022. Battery health 92% (report attached on request), Autopilot, glass roof, heat pump. Home charger can be sold separately. Clean title.",
		phase:       active, at: 160 * time.Minute, bids: 7},

	// Ending later today.
	{seller: 4, typ: english, currency: "EUR", start: 7_200,
		make: "Skoda", model: "Octavia A7", year: 2017, km: 210_000, fuel: "diesel", gearbox: "manual",
		drive: "fwd", body: "hatchback", color: "silver", cc: 1598, hp: 110, region: "orhei", sector: "Orhei",
		highlights:  "1.6 TDI, liftback, new timing belt",
		description: "Liftback with a huge boot. Timing belt and water pump replaced at 205,000 km. Navigation, parking sensors front and rear. Ready to drive, technical inspection valid until next autumn.",
		phase:       active, at: 5 * time.Hour, bids: 6},
	{seller: 1, typ: reserve, currency: "EUR", start: 26_000, reserve: 31_000,
		make: "Lexus", model: "RX 450h", year: 2016, km: 142_000, fuel: "hybrid", gearbox: "automatic",
		drive: "awd", body: "suv", color: "black", cc: 3456, hp: 313, region: "chisinau", sector: "centru",
		highlights:  "F Sport, Mark Levinson, head-up display",
		description: "F Sport package, Mark Levinson audio, head-up display, 360° cameras. Serviced at Lexus Kyiv and Chișinău. Hybrid battery checked in 2025, no issues.",
		phase:       active, at: 7 * time.Hour, bids: 8},
	{seller: 6, typ: english, currency: "EUR", start: 7_500,
		make: "Volkswagen", model: "Golf 7", year: 2016, km: 167_000, fuel: "lpg", gearbox: "manual",
		drive: "fwd", body: "hatchback", color: "red", cc: 1395, hp: 125, region: "chisinau", sector: "botanica",
		highlights:  "1.4 TSI with BRC gas, very cheap to run",
		description: "1.4 TSI with an Italian BRC gas system fitted in 2023, registered. Runs on LPG for about 5 lei per 10 km. Comfortline, climate control, Apple CarPlay.",
		phase:       active, at: 9 * time.Hour, bids: 10},

	// Ending this week.
	{seller: 5, typ: reserve, currency: "USD", start: 21_000, reserve: 26_000,
		make: "BMW", model: "520d G30", year: 2018, km: 165_000, fuel: "diesel", gearbox: "automatic",
		drive: "awd", body: "sedan", color: "black", cc: 1995, hp: 190, region: "chisinau", sector: "buiucani",
		highlights:  "xDrive, M Sport, imported from the USA",
		description: "M Sport package, xDrive, Harman Kardon, comfort access. Imported from the USA, Carfax available. Recently serviced: oil, filters, brake pads all round.",
		phase:       active, at: 26 * time.Hour, bids: 5},
	{seller: 8, typ: reserve, currency: "EUR", start: 19_500, reserve: 24_000,
		make: "Mercedes-Benz", model: "E 220 d W213", year: 2017, km: 189_000, fuel: "diesel", gearbox: "automatic",
		drive: "rwd", body: "sedan", color: "silver", cc: 1950, hp: 194, region: "chisinau", sector: "riscani",
		highlights:  "Avantgarde, widescreen cockpit, LED Multibeam",
		description: "Avantgarde line, widescreen cockpit, Multibeam LED, Burmester sound. Brought from Belgium, serviced at Mercedes. Interior in excellent condition, non-smoker.",
		phase:       active, at: 31 * time.Hour, bids: 4},
	{seller: 2, typ: buyNow, currency: "EUR", start: 24_000, buyNow: 31_500,
		make: "Toyota", model: "RAV4", year: 2020, km: 64_000, fuel: "hybrid", gearbox: "automatic",
		drive: "awd", body: "suv", color: "white", cc: 2487, hp: 222, region: "chisinau", sector: "centru",
		highlights:  "2.5 Hybrid AWD, Style, warranty until 2027",
		description: "Bought new in Moldova, Toyota hybrid warranty extended until 2027. Style trim, 360° camera, electric tailgate. Buy now and it is yours today.",
		phase:       active, at: 44 * time.Hour},
	{seller: 6, typ: english, currency: "EUR", start: 6_800,
		make: "Renault", model: "Megane 4", year: 2017, km: 176_000, fuel: "diesel", gearbox: "manual",
		drive: "fwd", body: "wagon", color: "brown", cc: 1461, hp: 110, region: "ungheni", sector: "Ungheni",
		highlights:  "1.5 dCi Grandtour, 4 l/100 km",
		description: "Grandtour estate, very economical. Brought from France in 2022. R-Link navigation, keyless entry. New tyres this summer.",
		phase:       active, at: 52 * time.Hour, bids: 3},
	{seller: 5, typ: reserve, currency: "EUR", start: 15_500, reserve: 16_500,
		make: "Hyundai", model: "Tucson", year: 2019, km: 98_000, fuel: "diesel", gearbox: "automatic",
		drive: "awd", body: "suv", color: "blue", cc: 1995, hp: 185, region: "cahul", sector: "Cahul",
		highlights:  "2.0 CRDi 4WD, panoramic roof",
		description: "Top trim with a panoramic roof, heated and ventilated seats, Krell audio. Brought from South Korea via Germany. Regular services, receipts available.",
		phase:       active, at: 3 * day, bids: 6},
	{seller: 8, typ: english, currency: "MDL", start: 120_000,
		make: "Opel", model: "Astra K", year: 2017, km: 188_000, fuel: "diesel", gearbox: "manual",
		drive: "fwd", body: "hatchback", color: "white", cc: 1598, hp: 136, region: "soroca", sector: "Soroca",
		highlights:  "1.6 CDTi, priced in lei, ready to drive",
		description: "Reliable everyday car, serviced on time. Air conditioning, cruise control, heated steering wheel. Price in lei, can be viewed in Soroca any day.",
		phase:       active, at: 3*day + 6*time.Hour, bids: 4},
	{seller: 9, typ: english, currency: "EUR", start: 5_200,
		make: "Ford", model: "Focus", year: 2015, km: 145_000, fuel: "petrol", gearbox: "manual",
		drive: "fwd", body: "hatchback", color: "grey", cc: 999, hp: 125, region: "gagauzia", sector: "Comrat",
		highlights:  "1.0 EcoBoost, Titanium, low mileage",
		description: "Titanium trim, Sync infotainment, parking sensors. Brought from Germany, low mileage for its age. Viewing in Comrat.",
		phase:       active, at: 4 * day},
	{seller: 11, typ: buyNow, currency: "EUR", start: 19_000, buyNow: 23_900,
		make: "Kia", model: "Sportage", year: 2021, km: 41_000, fuel: "petrol", gearbox: "automatic",
		drive: "fwd", body: "suv", color: "grey", cc: 1591, hp: 177, region: "ialoveni", sector: "Ialoveni",
		highlights:  "1.6 T-GDi DCT, like new, 41,000 km",
		description: "Bought new in Moldova, still under the 7-year Kia warranty. Never in an accident, garaged. All services at the dealer.",
		phase:       active, at: 4*day + 3*time.Hour},
	{seller: 10, typ: english, currency: "EUR", start: 14_000,
		make: "Mitsubishi", model: "Outlander PHEV", year: 2018, km: 112_000, fuel: "plug_in_hybrid", gearbox: "automatic",
		drive: "awd", body: "suv", color: "white", cc: 1998, hp: 203, region: "straseni", sector: "Strășeni",
		highlights:  "Plug-in hybrid, 45 km on electricity",
		description: "Charges from a regular socket, about 45 km on electricity in summer. Brought from the Netherlands. Instyle trim, leather, sunroof.",
		phase:       active, at: 5 * day, bids: 5},
	{seller: 13, typ: reserve, currency: "EUR", start: 13_000, reserve: 16_500,
		make: "Audi", model: "A6 C7", year: 2015, km: 231_000, fuel: "diesel", gearbox: "automatic",
		drive: "awd", body: "sedan", color: "black", cc: 2967, hp: 272, region: "hincesti", sector: "Hîncești",
		highlights:  "3.0 TDI quattro, S line, Bose",
		description: "S line inside and out, quattro, Bose audio, air suspension working well. Chain and S tronic serviced at 220,000 km.",
		phase:       active, at: 5*day + 8*time.Hour, bids: 3},
	{seller: 12, typ: english, currency: "EUR", start: 9_000,
		make: "Toyota", model: "Prius", year: 2017, km: 154_000, fuel: "hybrid", gearbox: "automatic",
		drive: "fwd", body: "hatchback", color: "silver", cc: 1798, hp: 122, region: "chisinau", sector: "riscani",
		highlights:  "1.8 Hybrid, 4 l/100 km in town",
		description: "Very economical in town. Hybrid battery tested in 2025. Imported from Germany, private use only, not a taxi.",
		phase:       active, at: 6 * day, bids: 4},
	{seller: 15, typ: english, currency: "MDL", start: 105_000,
		make: "Fiat", model: "Doblo", year: 2014, km: 255_000, fuel: "diesel", gearbox: "manual",
		drive: "fwd", body: "minivan", color: "white", cc: 1598, hp: 105, region: "cimislia", sector: "Cimișlia",
		highlights:  "1.6 Multijet, 5 seats, for work or family",
		description: "Practical and cheap to maintain. Sliding doors on both sides, roof rails. Price in lei.",
		phase:       active, at: 6*day + 4*time.Hour},

	// Upcoming.
	{seller: 14, typ: english, currency: "MDL", start: 230_000,
		make: "Dacia", model: "Duster", year: 2020, km: 89_000, fuel: "diesel", gearbox: "manual",
		drive: "awd", body: "suv", color: "orange", cc: 1461, hp: 115, region: "edinet", sector: "Edineț",
		highlights:  "1.5 dCi 4x4, bought new in Moldova",
		description: "Bought new at the official dealer, one owner. 4x4, great on country roads. Towbar fitted.",
		phase:       upcoming, at: 20 * time.Hour},
	{seller: 2, typ: reserve, currency: "EUR", start: 20_000, reserve: 25_000,
		make: "Volvo", model: "XC60", year: 2018, km: 158_000, fuel: "diesel", gearbox: "automatic",
		drive: "awd", body: "suv", color: "blue", cc: 1969, hp: 190, region: "chisinau", sector: "centru",
		highlights:  "D4 AWD Inscription, Pilot Assist",
		description: "Inscription trim, Pilot Assist, panoramic roof, Bowers & Wilkins audio. Imported from Sweden.",
		phase:       upcoming, at: 28 * time.Hour},
	{seller: 15, typ: english, currency: "EUR", start: 16_000,
		make: "Honda", model: "CR-V", year: 2017, km: 128_000, fuel: "petrol", gearbox: "automatic",
		drive: "awd", body: "suv", color: "red", cc: 1498, hp: 193, region: "floresti", sector: "Florești",
		highlights:  "1.5 Turbo AWD, Executive",
		description: "Executive trim, leather, sunroof. Imported from the USA, clean history.",
		phase:       upcoming, at: 2 * day},
	{seller: 7, typ: english, currency: "EUR", start: 11_000,
		make: "Nissan", model: "Leaf", year: 2019, km: 63_000, fuel: "electric", gearbox: "automatic",
		drive: "fwd", body: "hatchback", color: "white", cc: 0, hp: 150, region: "chisinau", sector: "buiucani",
		highlights:  "40 kWh, 11 of 12 battery bars, about 250 km",
		description: "40 kWh battery with 11 of 12 bars, about 250 km of range in summer. Heat pump, ProPilot. Type 2 cable included.",
		phase:       upcoming, at: 2*day + 5*time.Hour},
	{seller: 13, typ: english, currency: "EUR", start: 14_500,
		make: "Mercedes-Benz", model: "Sprinter 316 CDI", year: 2016, km: 312_000, fuel: "diesel", gearbox: "manual",
		drive: "rwd", body: "van", color: "white", cc: 2143, hp: 163, region: "causeni", sector: "Căușeni",
		highlights:  "Long wheelbase, high roof, cargo van",
		description: "Cargo van, long wheelbase and high roof. Used for deliveries, serviced every 15,000 km. New clutch.",
		phase:       upcoming, at: 3 * day},
	{seller: 16, typ: buyNow, currency: "USD", start: 22_000, buyNow: 27_500,
		make: "Toyota", model: "Hilux", year: 2018, km: 141_000, fuel: "diesel", gearbox: "manual",
		drive: "awd", body: "pickup", color: "silver", cc: 2393, hp: 150, region: "drochia", sector: "Drochia",
		highlights:  "2.4 D-4D double cab, hardtop",
		description: "Double cab with a hardtop and towbar. Used on the farm and on the road, no rust. Brought from Poland.",
		phase:       upcoming, at: 3*day + 7*time.Hour},
	{seller: 7, typ: reserve, currency: "EUR", start: 18_500, reserve: 21_000,
		make: "Mazda", model: "CX-5", year: 2019, km: 76_000, fuel: "petrol", gearbox: "automatic",
		drive: "awd", body: "suv", color: "red", cc: 2488, hp: 194, region: "chisinau", sector: "ciocana",
		highlights:  "2.5 AWD, Soul Red, Bose, head-up display",
		description: "Soul Red Crystal paint, Bose, head-up display, 360° camera. Brought from Italy, one owner there.",
		phase:       upcoming, at: 4 * day},
	{seller: 1, typ: english, currency: "EUR", start: 15_000,
		make: "Skoda", model: "Superb 3", year: 2019, km: 175_000, fuel: "diesel", gearbox: "automatic",
		drive: "fwd", body: "sedan", color: "black", cc: 1968, hp: 190, region: "chisinau", sector: "centru",
		highlights:  "2.0 TDI DSG, L&K, massage seats",
		description: "Laurin & Klement trim: massage seats, Canton audio, Matrix LED. Highway kilometres mostly.",
		phase:       upcoming, at: 5 * day},
	{seller: 6, typ: reserve, currency: "EUR", start: 21_000, reserve: 26_000,
		make: "BMW", model: "X5 F15", year: 2015, km: 205_000, fuel: "diesel", gearbox: "automatic",
		drive: "awd", body: "suv", color: "white", cc: 2993, hp: 258, region: "ungheni", sector: "Ungheni",
		highlights:  "xDrive30d, M package, soft-close doors",
		description: "M package, soft-close doors, panoramic roof, Harman Kardon. Gearbox oil changed at 200,000 km.",
		phase:       upcoming, at: 6 * day},

	// Waiting for review.
	{seller: 12, typ: english, currency: "EUR", start: 12_500,
		make: "Mini", model: "Cooper S Cabrio", year: 2016, km: 92_000, fuel: "petrol", gearbox: "automatic",
		drive: "fwd", body: "convertible", color: "yellow", cc: 1998, hp: 192, region: "chisinau", sector: "centru",
		highlights:  "2.0 Turbo, John Cooper Works package",
		description: "JCW aerodynamic package, Harman Kardon, electric soft top works perfectly. Summer car, garaged in winter.",
		phase:       pending},
	{seller: 3, typ: reserve, currency: "USD", start: 25_000, reserve: 30_000,
		make: "Porsche", model: "Cayenne Diesel", year: 2014, km: 198_000, fuel: "diesel", gearbox: "automatic",
		drive: "awd", body: "suv", color: "grey", cc: 2967, hp: 245, region: "chisinau", sector: "botanica",
		highlights:  "3.0 V6 diesel, air suspension, Bose",
		description: "Air suspension, Bose, sport chrono. Imported from Germany. Recently serviced, new brake discs.",
		phase:       pending},
}

// wmi is each make's world manufacturer identifier, the VIN's first three characters.
var wmi = map[string]string{
	"Volkswagen": "WVW", "Toyota": "JTD", "Dacia": "UU1", "Tesla": "5YJ", "Skoda": "TMB", "Lexus": "JTJ",
	"BMW": "WBA", "Mercedes-Benz": "WDD", "Renault": "VF1", "Hyundai": "TMA", "Opel": "W0L", "Ford": "WF0",
	"Kia": "U5Y", "Mitsubishi": "JMB", "Audi": "WAU", "Fiat": "ZFA", "Volvo": "YV1", "Honda": "SHS",
	"Nissan": "SJN", "Mazda": "JMZ", "Mini": "WMW",
	"Porsche": "WP1",
}

// vin returns a made-up VIN for lot i: the make's WMI, then the year and a serial. It has the
// right format (17 characters, no I, O or Q) and is unique per lot.
func vin(l lot, i int) string {
	return fmt.Sprintf("%sZZZ%02dMDA%06d", wmi[l.make], l.year%100, i+1)
}
