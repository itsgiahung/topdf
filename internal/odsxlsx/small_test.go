package odsxlsx

import "testing"

func TestPercent(t *testing.T) {
	for in, want := range map[string]int{"100%": 100, " 49.6% ": 50, "0%": 0, "-5%": 0, "5000%": 0, "big": 0} {
		if got := percent(in); got != want {
			t.Errorf("%q = %d, want %d", in, got, want)
		}
	}
}
