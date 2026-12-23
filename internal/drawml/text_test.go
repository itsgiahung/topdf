package drawml

import (
	"testing"
	"time"
)

// Numbered bullets count in every style of PowerPoint.
func TestAutoNumbers(t *testing.T) {
	for _, c := range []struct {
		kind string
		n    int64
		want string
	}{
		{"arabicPeriod", 3, "3."}, {"arabicParenR", 3, "3)"}, {"arabicParenBoth", 3, "(3)"}, {"arabicPlain", 3, "3"},
		{"alphaLcPeriod", 2, "b."}, {"alphaUcParenR", 28, "AB)"}, {"alphaLcPeriod", 0, "0."},
		{"romanLcPeriod", 1999, "mcmxcix."}, {"romanUcPeriod", 4, "IV."}, {"romanUcPeriod", 4000, "4000."},
		{"circleNumDbPlain", 1, "①"}, {"circleNumDbPlain", 21, "21"},
	} {
		if got := autoNum(c.kind, c.n); got != c.want {
			t.Errorf("%s %d = %q, want %q", c.kind, c.n, got, c.want)
		}
	}
}

// Date fields are written in the US and the Vietnamese way.
func TestDateFields(t *testing.T) {
	day := time.Date(2026, 12, 23, 9, 5, 7, 0, time.UTC) // a Wednesday
	for _, c := range []struct{ kind, lang, want string }{
		{"datetime", "en-US", "12/23/2026"}, {"datetime1", "", "12/23/2026"}, {"datetime2", "en-US", "Wednesday, December 23, 2026"}, {"datetime13", "en-US", "9:05:07 AM"},
		{"datetime", "vi-VN", "23/12/2026"}, {"datetime2", "vi", "Thứ Tư, ngày 23 tháng 12 năm 2026"}, {"datetime3", "vi-VN", "ngày 23 tháng 12 năm 2026"},
		{"datetime5", "vi-VN", "23-12-26"}, {"datetime6", "vi-VN", "tháng 12 năm 2026"}, {"datetime8", "vi-VN", "23/12/2026 09:05"},
		{"datetime9", "vi-VN", "23/12/2026 09:05:07"}, {"datetime10", "vi-VN", "09:05"}, {"datetime11", "vi-VN", "09:05:07"},
		{"datetime99", "en-US", ""}, {"datetime", "fr-FR", ""}, {"slidenum", "en-US", ""},
	} {
		if got, ok := dateText(c.kind, c.lang, day); got != c.want || ok != (c.want != "") {
			t.Errorf("%s %s = %q %v, want %q", c.kind, c.lang, got, ok, c.want)
		}
	}
}
