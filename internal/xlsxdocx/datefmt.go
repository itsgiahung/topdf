package xlsxdocx

import (
	"math"
	"strconv"
	"strings"
	"time"
)

var (
	monthsShort = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	monthsLong  = [12]string{"January", "February", "March", "April", "May", "June", "July",
		"August", "September", "October", "November", "December"}
	daysShort = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	daysLong  = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	viMonths  = [12]string{"Tháng Một", "Tháng Hai", "Tháng Ba", "Tháng Tư", "Tháng Năm", "Tháng Sáu",
		"Tháng Bảy", "Tháng Tám", "Tháng Chín", "Tháng Mười", "Tháng Mười Một", "Tháng Mười Hai"}
	viDays = [7]string{"Chủ Nhật", "Thứ Hai", "Thứ Ba", "Thứ Tư", "Thứ Năm", "Thứ Sáu", "Thứ Bảy"}
)

// formatDate renders a date or time section. The serial number counts days
// since 1899-12-31, with the false leap day of 1900, or since 1904-01-01.
func (nf *numFmt) formatDate(v float64, sec *nfSect) string {
	if v < 0 || v > 2958465 { // outside the years Excel can name
		return "###"
	}
	places := 0
	for i, t := range sec.toks {
		if t.kind == '.' {
			places = max(places, secPlaces(sec, i))
		}
	}
	// Rounded as a whole, so that a moment before midnight is the next day.
	parts := pow10(places)
	ticks := int64(math.Round(v * 86400 * float64(parts)))
	v = float64(ticks/int64(86400*parts)) + float64(ticks%int64(86400*parts))/float64(86400*parts)
	secs, rest := int(ticks/int64(parts)%86400), int(ticks%int64(parts))
	y, mo, d := civil(v, nf.d1904)
	h, mi, s := secs/3600%24, secs/60%60, secs%60
	afternoon := h >= 12
	ampm := hasAMPM(sec)
	// minutes or months: an m beside an h or an s is a minute
	mins := make([]bool, len(sec.toks))
	var dt []int
	for i, t := range sec.toks {
		if t.kind == 't' && t.t != "" && t.t != "AM" && t.t != "A/P" {
			dt = append(dt, i) // elapsed times count as neighbours too
		}
	}
	for k, i := range dt {
		if sec.toks[i].t[0] != 'm' && sec.toks[i].t[0] != 'M' {
			continue
		}
		if k > 0 && isH(sec.toks[dt[k-1]]) || k < len(dt)-1 && isS(sec.toks[dt[k+1]]) {
			mins[i] = true
		}
	}
	var b strings.Builder
	for i, t := range sec.toks {
		switch t.kind {
		case 'l':
			b.WriteString(t.t)
		case 'f':
			b.WriteString(" ")
		case '.':
			b.WriteByte('.')
			if n := secPlaces(sec, i); n > 0 {
				b.WriteString(pad(strconv.Itoa(rest/pow10(places-n)), n))
			}
		case 'd':
			// decimal placeholders right after the seconds: part of the fraction
		default:
			if t.t == "" {
				continue
			}
			c, n := t.t[0], int(t.d)
			switch {
			case t.t[0] == '[': // elapsed
				code := t.t[1 : len(t.t)-1]
				total := int(v*86400 + 0.5)
				switch code[0] {
				case 'h', 'H':
					b.WriteString(pad(strconv.Itoa(total/3600), strings.Count(code, "h")+strings.Count(code, "H")))
				case 'm', 'M':
					b.WriteString(pad(strconv.Itoa(total/60), strings.Count(code, "m")+strings.Count(code, "M")))
				default:
					b.WriteString(pad(strconv.Itoa(total), strings.Count(code, "s")+strings.Count(code, "S")))
				}
			case c == 'y' || c == 'Y':
				if n >= 3 {
					b.WriteString(strconv.Itoa(y))
				} else {
					b.WriteString(pad(strconv.Itoa(y%100), 2))
				}
			case (c == 'm' || c == 'M') && mins[i]:
				b.WriteString(pad(strconv.Itoa(mi), n))
			case c == 'm' || c == 'M':
				switch n {
				case 1:
					b.WriteString(strconv.Itoa(mo))
				case 2:
					b.WriteString(pad(strconv.Itoa(mo), 2))
				case 3:
					if sec.vietnamese {
						b.WriteString("Tháng " + strconv.Itoa(mo))
					} else {
						b.WriteString(monthsShort[mo-1])
					}
				case 4:
					if sec.vietnamese {
						b.WriteString(viMonths[mo-1])
					} else {
						b.WriteString(monthsLong[mo-1])
					}
				default:
					b.WriteByte(monthsLong[mo-1][0])
				}
			case c == 'd' || c == 'D':
				switch n {
				case 1:
					b.WriteString(strconv.Itoa(d))
				case 2:
					b.WriteString(pad(strconv.Itoa(d), 2))
				case 3:
					wd := weekday(v, nf.d1904)
					if sec.vietnamese {
						if wd == 0 {
							b.WriteString("CN")
						} else {
							b.WriteString("T" + strconv.Itoa(wd+1))
						}
					} else {
						b.WriteString(daysShort[wd])
					}
				default:
					wd := weekday(v, nf.d1904)
					if sec.vietnamese {
						b.WriteString(viDays[wd])
					} else {
						b.WriteString(daysLong[wd])
					}
				}
			case c == 'h' || c == 'H':
				hh := h
				if ampm {
					hh = h % 12
					if hh == 0 {
						hh = 12
					}
				}
				b.WriteString(pad(strconv.Itoa(hh), n))
			case c == 's' || c == 'S':
				b.WriteString(pad(strconv.Itoa(s), n))
			case t.t == "AM":
				if afternoon {
					b.WriteString("PM")
				} else {
					b.WriteString("AM")
				}
			case t.t == "A/P":
				if afternoon {
					b.WriteByte('P')
				} else {
					b.WriteByte('A')
				}
			}
		}
	}
	return b.String()
}

// secPlaces counts the zeros of the .00 that follows the seconds. Excel has at
// most three.
func secPlaces(sec *nfSect, at int) int {
	n := 0
	for _, t := range sec.toks[at+1:] {
		if t.kind == 'd' {
			n++
			continue
		}
		break
	}
	return min(n, 3)
}

func pow10(n int) int {
	p := 1
	for range n {
		p *= 10
	}
	return p
}

func isH(t nfTok) bool {
	return len(t.t) > 0 && (t.t[0] == 'h' || t.t[0] == 'H' ||
		strings.HasPrefix(t.t, "[") && len(t.t) > 1 && (t.t[1] == 'h' || t.t[1] == 'H'))
}

func isS(t nfTok) bool {
	return len(t.t) > 0 && (t.t[0] == 's' || t.t[0] == 'S' ||
		strings.HasPrefix(t.t, "[") && len(t.t) > 1 && (t.t[1] == 's' || t.t[1] == 'S'))
}

func hasAMPM(sec *nfSect) bool {
	for _, t := range sec.toks {
		if t.t == "AM" || t.t == "A/P" {
			return true
		}
	}
	return false
}

func pad(s string, n int) string {
	for len(s) < n {
		s = "0" + s
	}
	return s
}

// civil turns a serial number into a date. The 1900 system has a leap day
// that never happened, at serial 60.
func civil(v float64, d1904 bool) (y, m, d int) {
	if d1904 {
		t := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(v))
		return t.Year(), int(t.Month()), t.Day()
	}
	s := int(v)
	switch {
	case s == 60:
		return 1900, 2, 29
	case s >= 61:
		t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, s)
		return t.Year(), int(t.Month()), t.Day()
	default:
		t := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC).AddDate(0, 0, s)
		return t.Year(), int(t.Month()), t.Day()
	}
}

// weekday gives 0 for Sunday to 6 for Saturday.
func weekday(v float64, d1904 bool) int {
	if !d1904 { // the count starts on a Sunday that never was
		return ((int(v)-1)%7 + 7) % 7
	}
	return (5 + int(v)) % 7
}
