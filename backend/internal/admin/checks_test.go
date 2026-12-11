package admin

import (
	"testing"
	"time"
)

func TestReviewChecks(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	photos := []string{"1", "2", "3", "4", "5"}
	good := QueueItem{
		StartPriceEUR: 7_200_00,
		Car:           Car{VIN: "WVWZZZ3CZJE123456", Year: 2018, MileageKm: 120_000},
		Photos:        photos,
	}
	tests := []struct {
		name   string
		change func(q *QueueItem)
		failed CheckName // "" = all pass
	}{
		{"all good", func(*QueueItem) {}, ""},
		{"short VIN", func(q *QueueItem) { q.Car.VIN = "WVWZZZ3CZJE12345" }, CheckVIN},
		{"VIN with O", func(q *QueueItem) { q.Car.VIN = "WVWZZZ3CZJE12345O" }, CheckVIN},
		{"four photos", func(q *QueueItem) { q.Photos = photos[:4] }, CheckPhotos},
		{"too many km", func(q *QueueItem) { q.Car.MileageKm = 400_000 }, CheckMileage}, // 8 years × 40,000 = 320,000
		{"too few km for an old car", func(q *QueueItem) { q.Car.MileageKm = 9_000 }, CheckMileage},
		{"new car with few km", func(q *QueueItem) { q.Car.Year, q.Car.MileageKm = 2026, 10 }, ""},
		{"two-year-old car with few km", func(q *QueueItem) { q.Car.Year, q.Car.MileageKm = 2024, 500 }, ""},
		{"next year's model, a year of km", func(q *QueueItem) { q.Car.Year, q.Car.MileageKm = 2027, 40_000 }, ""},
		{"price under €500", func(q *QueueItem) { q.StartPriceEUR = 300_00 }, CheckPrice},
		{"price exactly €500", func(q *QueueItem) { q.StartPriceEUR = 500_00 }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := good
			tt.change(&q)
			checks := ReviewChecks(q, now)
			if len(checks) != 4 {
				t.Fatalf("got %d checks, want 4", len(checks))
			}
			for _, c := range checks {
				if wantOK := c.Name != tt.failed; c.OK != wantOK {
					t.Errorf("%s: OK = %v, want %v", c.Name, c.OK, wantOK)
				}
			}
		})
	}
}
