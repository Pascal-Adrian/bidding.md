package maib

import "testing"

// TestAmountFormat: MAIB's decimal strings ↔ minor units, without floats.
func TestAmountFormat(t *testing.T) {
	parse := map[string]int64{"125.50": 12550, "125.5": 12550, "125": 12500, "0.01": 1, "0.00": 0}
	for in, want := range parse {
		if got, ok := parseAmount(in); !ok || got != want {
			t.Errorf("parseAmount(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", ".50", "1.234", "-1.00", "+1", "1,50", "1 .00", "abc", "99999999999999999999"} {
		if got, ok := parseAmount(bad); ok {
			t.Errorf("parseAmount(%q) = %d, want rejected", bad, got)
		}
	}
	format := map[int64]string{12550: "125.50", 1: "0.01", 100: "1.00", 1234505: "12345.05"}
	for in, want := range format {
		if got := formatAmount(in); got != want {
			t.Errorf("formatAmount(%d) = %q, want %q", in, got, want)
		}
	}
}
