package xlsxdocx

import (
	"math"
	"strconv"
	"strings"
)

// dec15 gives the plain decimal form with at most 15 significant digits.
func dec15(v float64) string {
	if v == 0 {
		return "0"
	}
	s := strconv.FormatFloat(v, 'g', 15, 64)
	i := strings.IndexAny(s, "eE")
	if i < 0 {
		return s
	}
	mant, exp := s[:i], 0
	if _, err := strconv.Atoi(s[i+1:]); err == nil {
		exp, _ = strconv.Atoi(s[i+1:])
	}
	neg := false
	if mant[0] == '-' {
		neg, mant = true, mant[1:]
	}
	digits := strings.Replace(mant, ".", "", 1)
	point := exp + 1
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	switch {
	case point <= 0:
		b.WriteString("0.")
		for j := 0; j < -point; j++ {
			b.WriteByte('0')
		}
		b.WriteString(digits)
	case point < len(digits):
		b.WriteString(digits[:point])
		b.WriteByte('.')
		b.WriteString(digits[point:])
	default:
		b.WriteString(digits)
		for j := len(digits); j < point; j++ {
			b.WriteByte('0')
		}
	}
	return b.String()
}

// roundDec rounds a plain decimal string to n decimals, half away from zero.
func roundDec(s string, n int) string {
	neg := s[0] == '-'
	if neg {
		s = s[1:]
	}
	ip, dp := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		ip, dp = s[:i], s[i+1:]
	}
	if len(dp) <= n {
		for len(dp) < n {
			dp += "0"
		}
		out := ip
		if n > 0 {
			out += "." + dp
		}
		if neg {
			out = "-" + out
		}
		return out
	}
	keep, next := dp[:n], dp[n]
	if next >= '5' {
		if n == 0 {
			ip = addOne(ip)
		} else {
			keep = addOne(keep)
			if len(keep) > n {
				ip = addOne(ip)
				keep = keep[1:]
			}
		}
	}
	out := ip
	if n > 0 {
		out += "." + keep
	}
	if neg {
		out = "-" + out
	}
	return out
}

func addOne(s string) string {
	b := []byte(s)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < '9' {
			b[i]++
			return string(b)
		}
		b[i] = '0'
	}
	return "1" + string(b)
}

// general formats a number the way Excel's General does: plain when at most 11
// characters, fewer decimals when the column is narrow, then scientific.
func general(v float64, fits func(string) bool) string {
	if fits == nil {
		fits = func(string) bool { return true }
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "#NUM!"
	}
	s := dec15(v)
	if s == "0" {
		return "0"
	}
	abs := math.Abs(v)
	if abs >= 1e-4 && fits(s) && len(s) <= 11 {
		return s
	}
	if abs >= 1e-4 {
		if i := strings.IndexByte(s, '.'); i >= 0 {
			for d := len(s) - i - 2; d >= 0; d-- {
				t := roundDec(s, d)
				if strings.Contains(t, ".") {
					t = strings.TrimRight(strings.TrimRight(t, "0"), ".")
				}
				if len(t) <= 11 && fits(t) {
					return t
				}
			}
		}
		if len(s) <= 11 && fits(s) {
			return s
		}
	}
	for e := 5; e >= 0; e-- {
		t := fixExp(strconv.FormatFloat(v, 'e', e, 64))
		if i := strings.IndexByte(t, 'E'); i > 0 {
			for t[i-1] != '.' && t[i-1] >= '0' && t[i-1] <= '9' && strings.HasSuffix(t[:i], "0") {
				t = t[:i-1] + t[i:]
				i--
			}
			if t[i-1] == '.' { // 1.E+20 shrinks to 1E+20
				t = t[:i-1] + t[i:]
			}
		}
		if len(t) <= 11 && fits(t) {
			return t
		}
	}
	return "###"
}

// fixExp gives exponents two digits, as Excel does: 1.2E+5 becomes 1.2E+05.
func fixExp(s string) string {
	s = strings.Replace(s, "e", "E", 1)
	i := strings.IndexByte(s, 'E')
	if i < 0 {
		return s
	}
	mant, exp := s[:i], s[i+1:]
	sign := "+"
	if exp[0] == '+' || exp[0] == '-' {
		sign, exp = exp[:1], exp[1:]
	}
	for len(exp) < 2 {
		exp = "0" + exp
	}
	return mant + "E" + sign + exp
}
