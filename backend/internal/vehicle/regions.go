package vehicle

// Region is a first-level administrative unit of Moldova: a municipality, a raion or the
// Gagauzia autonomous territory. The slug is stored and used in filters; the name is shown.
type Region struct {
	Slug string
	Name string
}

// RegionChisinau is the only region whose sector must come from a fixed list.
const RegionChisinau = "chisinau"

// regions is the fixed list (Chișinău and Bălți municipalities, Gagauzia, the 32 raions),
// sorted by slug. Municipalities and districts on the left bank of the Dniester are not listed:
// cars registered there are not customs-cleared in Moldova.
var regions = []Region{
	{"anenii-noi", "Anenii Noi"}, {"balti", "Bălți"}, {"basarabeasca", "Basarabeasca"},
	{"briceni", "Briceni"}, {"cahul", "Cahul"}, {"calarasi", "Călărași"},
	{"cantemir", "Cantemir"}, {"causeni", "Căușeni"}, {"chisinau", "Chișinău"},
	{"cimislia", "Cimișlia"}, {"criuleni", "Criuleni"}, {"donduseni", "Dondușeni"},
	{"drochia", "Drochia"}, {"dubasari", "Dubăsari"}, {"edinet", "Edineț"},
	{"falesti", "Fălești"}, {"floresti", "Florești"}, {"gagauzia", "Găgăuzia"},
	{"glodeni", "Glodeni"}, {"hincesti", "Hîncești"}, {"ialoveni", "Ialoveni"},
	{"leova", "Leova"}, {"nisporeni", "Nisporeni"}, {"ocnita", "Ocnița"},
	{"orhei", "Orhei"}, {"rezina", "Rezina"}, {"riscani", "Rîșcani"},
	{"singerei", "Sîngerei"}, {"soldanesti", "Șoldănești"}, {"soroca", "Soroca"},
	{"stefan-voda", "Ștefan Vodă"}, {"straseni", "Strășeni"}, {"taraclia", "Taraclia"},
	{"telenesti", "Telenești"}, {"ungheni", "Ungheni"},
}

// chisinauSectors are the five sectors of the Chișinău municipality.
var chisinauSectors = []Region{
	{"botanica", "Botanica"}, {"buiucani", "Buiucani"}, {"centru", "Centru"},
	{"ciocana", "Ciocana"}, {"riscani", "Râșcani"},
}

// Regions returns a copy of the region list, sorted by slug.
func Regions() []Region { return append([]Region(nil), regions...) }

// ChisinauSectors returns a copy of Chișinău's sectors.
func ChisinauSectors() []Region { return append([]Region(nil), chisinauSectors...) }

// findRegion returns the region with the given slug in list.
func findRegion(list []Region, slug string) (Region, bool) {
	for _, r := range list {
		if r.Slug == slug {
			return r, true
		}
	}
	return Region{}, false
}
