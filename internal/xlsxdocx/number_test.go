package xlsxdocx

import (
	"math"
	"strings"
	"testing"
)

// fmtNum formats one value with one code, with all the room it wants.
func fmtNum(code string, v float64) string {
	nf := parseNumFmt(code)
	s, _ := nf.format(v, false, "", func(string) bool { return true })
	return s
}

// fmtTxt formats text with one code.
func fmtTxt(code, text string) string {
	nf := parseNumFmt(code)
	s, _ := nf.format(0, true, text, func(string) bool { return true })
	return s
}

// fmtNarrow formats with a room of the given width in px at 11 pt, the way a
// cell does: what does not fit turns into ###.
func fmtNarrow(code string, v float64, w float64) string {
	nf := parseNumFmt(code)
	m := &measurer{room: 1000}
	f := font{name: "Calibri", size: 11}
	fits := func(t string) bool { return m.width([]run{{text: t}}, f)*4/3 <= w }
	s, _ := nf.format(v, false, "", fits)
	if s != "###" && !fits(s) {
		s = "###"
	}
	return s
}

// What these say was wrong once: a narrow General lost its zeros, a text next to
// General was dropped, and so was the language of a currency.
func TestNumberMistakes(t *testing.T) {
	for _, c := range []struct {
		code string
		v    float64
		room float64
		want string
	}{
		{"General", 100.4, 30, "100"}, {`General" km"`, 12, 200, "12 km"}, {`0;"minus "General`, -5, 200, "minus 5"},
		{`"$"0`, -5, 200, "-$5"}, {"0-00", -512, 200, "-5-12"}, {"#", 0, 200, ""}, {"#.00", .5, 200, ".50"},
		{"[$-42A]mmmm", 32, 200, "Tháng Hai"}, {`#,##0\ [$₫-42A]`, 1500, 200, "1,500 ₫"}, {"# ?????????/?????????", .5, 200, " 1/2"},
	} {
		if got := fmtNarrow(c.code, c.v, c.room); strings.TrimSpace(got) != strings.TrimSpace(c.want) {
			t.Errorf("%s of %v: %q, want %q", c.code, c.v, got, c.want)
		}
	}
}

// TestNumberFormats works every case out by hand, the way Excel shows it.
func TestNumberFormats(t *testing.T) {
	cases := []struct {
		code string
		v    float64
		want string
	}{
		// General
		{"General", 0, "0"},
		{"General", 42, "42"},
		{"General", -7.5, "-7.5"},
		{"General", 1234.5678, "1234.5678"},
		{"General", 12345678901.23, "12345678901"},
		{"General", 0.0000123456789, "1.23457E-05"},
		{"General", 1e+20, "1E+20"},
		{"General", 0.1, "0.1"},
		{"General", 1. / 3, "0.333333333"}, // eleven digits, as Excel's General

		// fixed and decimals
		{"0", 3.7, "4"},
		{"0", -3.7, "-4"},
		{"0.00", 3.14159, "3.14"},
		{"0.00", 2.5, "2.50"},
		{"00000", 42, "00042"},
		{"00000", -42, "-00042"},
		{"?", 3, "3"},
		{"???", 3, "  3"},
		{"0.0", 0.04, "0.0"},
		{"0.0", 0.05, "0.1"},
		{"#.##", 3.1, "3.1"},
		{"#.##", 3, "3."},
		{"#,##0", 1234567, "1,234,567"},
		{"#,##0 _₫\\đ", 1500, "1,500  đ"},
		{"#,##0", 300, "300"},
		{"#,##0.00", 1234.5, "1,234.50"},
		{"#,##0.00", 0, "0.00"},
		{"#,##0.00", 1234567.891, "1,234,567.89"},

		// rounding of the fifteen-digit tail
		{"0.000000000", 2.0000000005, "2.000000001"},
		{"0", 0.5, "1"},
		{"0", 1.5, "2"},
		{"0", 2.5, "3"},
		{"0.00", 1.005, "1.01"},
		{"0.00", 1.015, "1.02"}, // the fifteen-digit view rounds up

		// percent
		{"0%", 0.27, "27%"},
		{"0%", 1, "100%"},
		{"0.00%", 0.1234, "12.34%"},
		{"0.00%", 1.5, "150.00%"},

		// thousands scaling
		{"#,##0,", 12345, "12"},
		{"#,##0,", 1234567, "1,235"},
		{"0.0,", 1500, "1.5"},
		{"0,,", 1234567890, "1235"},
		{"#,##0.0,,", 12345678900, "12,345.7"},

		// scientific
		{"0.00E+00", 12345, "1.23E+04"},
		{"0.00E+00", 0.00012, "1.20E-04"},
		{"##0.0E+0", 12345, "12.3E+3"},
		{"0E+0", 9.5, "1E+1"},

		// fractions
		{"# ?/?", 0.25, " 1/4"},
		{"# ??/??", 3.14159, "3 14/99"},
		{"# ?/?", 1.5, "1 1/2"},
		{"# ?/?", 2.999, "3"},
		{"0/4", 1.75, "7/4"},

		// text and literals
		{"@", 0, "0"},
		{"\"yes\";\"no\"", 5, "yes"},
		{"\"yes\";\"no\"", -5, "no"},
		{"0\"kg\"", 70, "70kg"},
		{"\"#\"0", 12, "#12"},
		{"\\a0", 12, "a12"},
		{"0\"a\"0", 12, "1a2"},
		{"$0.00", 4.5, "$4.50"},

		// sections, signs and colours
		{"0;-0", 5, "5"},
		{"0;-0", -5, "-5"},
		{"0;(0)", -5, "(5)"},
		{"#,##0;[Red]-#,##0", -1200, "-1,200"},
		{"0.00_);(0.00)", -1.5, "(1.50)"},
		{"0;;\"zero\"", 0, "zero"},
		{"0;-0;\"zero\"", 0, "zero"},
		{"0;-0;\"zero\";\"text \"@", 0, "zero"},
		{"[>10]\"big\"0;\"small\"0", 12, "big12"},
		{"[>10]\"big\"0;\"small\"0", 4, "small4"},
		{"[<=3]\"low\"0;\"high\"0", 3, "low3"},
		{"[<>0]\"not zero\";\"zero\"", 0, "zero"},

		// fill
		{"0*x", 7, "7 "},
		{"*x0", 7, "\t7"},
		{"0_);(0_)", 5, "5 "},

		// dates, 1900 with its false leap day
		{"m/d/yyyy", 1, "1/1/1900"},
		{"m/d/yyyy", 59, "2/28/1900"},
		{"m/d/yyyy", 60, "2/29/1900"},
		{"m/d/yyyy", 61, "3/1/1900"},
		{"d-mmm-yy", 36892, "1-Jan-01"},
		{"yyyy-mm-dd", 36526, "2000-01-01"},
		{"mmmmm", 36892, "J"},
		{"mmmm d, yyyy", 36892, "January 1, 2001"},
		{"ddd", 36892, "Mon"},
		{"dddd", 1, "Sunday"},

		// times and elapsed times
		{"h:mm", 0.5, "12:00"},
		{"h:mm AM/PM", 0.5, "12:00 PM"},
		{"h:mm AM/PM", 0.75, "6:00 PM"},
		{"h:mm:ss AM/PM", 0.375, "9:00:00 AM"},
		{"[h]:mm", 1.25, "30:00"},
		{"[mm]:ss", 0.1, "144:00"},
		{"m/d/yy h:mm", 1.5, "1/1/00 12:00"},
		{"h \"h\"", 0.25, "6 h"},

		// the date system of 1904
		{"[$-409]mm/dd/yyyy", 1, "01/01/1900"},
	}
	for _, c := range cases {
		got := fmtNum(c.code, c.v)
		if got != c.want {
			t.Errorf("code %q value %g: got %q, want %q", c.code, c.v, got, c.want)
		}
	}
}

// TestNumberFormatColors checks the colour a section asks for.
func TestNumberFormatColors(t *testing.T) {
	nf := parseNumFmt("#,##0;[Red]-#,##0;[Blue]zero")
	if _, col := nf.format(-1200, false, "", func(string) bool { return true }); col != "FF0000" {
		t.Errorf("red section: got colour %q, want FF0000", col)
	}
	if _, col := nf.format(0, false, "", func(string) bool { return true }); col != "0000FF" {
		t.Errorf("blue section: got colour %q, want 0000FF", col)
	}
	if _, col := nf.format(7, false, "", func(string) bool { return true }); col != "" {
		t.Errorf("plain section: got colour %q, want none", col)
	}
}

// TestNumberTextSection checks the section that text takes.
func TestNumberTextSection(t *testing.T) {
	if got := fmtTxt("\"tel: \"@", "555"); got != "tel: 555" {
		t.Errorf("text section: got %q", got)
	}
}

// TestNumberTooNarrow checks the ### that a narrow column shows.
func TestNumberTooNarrow(t *testing.T) {
	if got := fmtNarrow("0.00", 123.456, 30); got != "###" {
		t.Errorf("narrow number: got %q, want ###", got)
	}
	if got := fmtNarrow("0.00", 3.4, 30); got != "3.40" {
		t.Errorf("fitting number: got %q, want 3.40", got)
	}
}

// TestNumberDate1904 checks the other date system.
func TestNumberDate1904(t *testing.T) {
	nf := parseNumFmt("m/d/yyyy")
	nf.d1904 = true
	if got, _ := nf.format(1, false, "", func(string) bool { return true }); got != "1/2/1904" {
		t.Errorf("1904 system: got %q, want 1/2/1904 (day 0 is the first)", got)
	}
	nf2 := parseNumFmt("m/d/yyyy")
	nf2.d1904 = true
	if got, _ := nf2.format(365.25, false, "", func(string) bool { return true }); got != "12/31/1904" {
		t.Errorf("1904 system day 365: got %q, want 12/31/1904", got)
	}
}

// TestNumberOutOfRangeDates checks the ### for serials that are no date.
func TestNumberOutOfRangeDates(t *testing.T) {
	if got := fmtNum("m/d/yyyy", -1); got != "###" {
		t.Errorf("negative serial: got %q, want ###", got)
	}
	if got := fmtNum("m/d/yyyy", 3e6); got != "###" {
		t.Errorf("serial too far: got %q, want ###", got)
	}
}

func TestFractionsAndTimesAtTheEdge(t *testing.T) {
	for _, c := range []struct {
		code string
		v    float64
		want string
	}{
		{`# ?/8`, .5, "4/8"},
		{`# ?/8`, 5, "5"},
		{`0/"20000000"`, .5, ""}, // only has to end
		{`yyyy-mm-dd hh:mm:ss`, 45292.999999, "2024-01-02 00:00:00"},
		{`hh:mm:ss.00`, .5, "12:00:00.00"},
		{`hh:mm:ss.00`, .5 + .75/86400, "12:00:00.75"},
		{`hh:mm:ss.00000000000000000000`, .5, "12:00:00.000"},
		{strings.Repeat("%", 160) + "0", 1, "###"},
	} {
		if got := strings.TrimSpace(fmtNum(c.code, c.v)); got != c.want && c.want != "" {
			t.Errorf("%s of %v: %q, want %q", c.code, c.v, got, c.want)
		}
	}
	if got := part([]value{text("abc"), number(math.NaN())}, false); got.kind != 'e' {
		t.Errorf("part of a text without a number: %+v", got)
	}
}
