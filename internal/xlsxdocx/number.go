package xlsxdocx

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

func (s *nfSect) match(v float64) bool {
	switch s.op {
	case '<':
		return v < s.val
	case '>':
		return v > s.val
	case '=':
		return v == s.val
	case 'L':
		return v <= s.val
	case 'G':
		return v >= s.val
	case '!':
		return v != s.val
	}
	return false
}

// section picks the section for a value: those with conditions first, then by
// position (positive, negative, zero, text). The second value tells whether
// the section is the positional one for negatives. nil means: text as is.
func (nf *numFmt) section(v float64, isText bool) (*nfSect, bool) {
	for _, s := range nf.sects {
		if s.op != 0 && !isText && s.match(v) {
			return s, false
		}
	}
	var plain []*nfSect
	for _, s := range nf.sects {
		if s.op == 0 {
			plain = append(plain, s)
		}
	}
	if len(plain) == 0 {
		return nil, false
	}
	if isText {
		if len(plain) >= 4 {
			return plain[3], false
		}
		for _, s := range plain {
			if s.text {
				return s, false
			}
		}
		return nil, false
	}
	i := 2
	switch {
	case v > 0:
		i = 0
	case v < 0:
		i = 1
	}
	negSec := i == 1 && len(plain) > 1
	if i >= len(plain) {
		i = 0
	}
	return plain[i], negSec
}

// format applies the number format; fits tells whether a string has room in
// the column (only General narrows, the rest give ###). The colour it gives
// overrides the font colour.
func (nf *numFmt) format(v float64, isText bool, text string, fits func(string) bool) (string, string) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "#NUM!", ""
	}
	sec, negSec := nf.section(v, isText)
	if sec == nil {
		return text, ""
	}
	switch {
	case sec.text:
		if !isText {
			return general(v, fits), sec.color
		}
	case sec.date:
		return nf.formatDate(v, sec), sec.color
	default:
		return nf.formatNumber(v, sec, negSec, fits), sec.color
	}
	return nf.atText(text, sec), sec.color
}

// atText runs a text section over a string value.
func (nf *numFmt) atText(text string, sec *nfSect) string {
	var b strings.Builder
	for _, t := range sec.toks {
		switch t.kind {
		case '@':
			b.WriteString(text)
		case 'l':
			b.WriteString(t.t)
		case 'f':
			b.WriteString(" ")
		}
	}
	return b.String()
}

// formatNumber renders a numeric section: digits, grouping, scaling, percent.
func (nf *numFmt) formatNumber(v float64, sec *nfSect, negSec bool, fits func(string) bool) string {
	if negSec {
		v = -v
	}
	if hasTok(sec, 'g') {
		var b strings.Builder
		for _, t := range sec.toks {
			switch t.kind {
			case 'g':
				b.WriteString(general(v, fits))
			case 'l', 'f':
				b.WriteString(t.t)
			}
		}
		return b.String()
	}
	// groups of integer digits, with the literal between them; one group is
	// the common case, a literal between placeholders splits the digits.
	type dgroup struct {
		pat []byte
		lit string
	}
	var groups []dgroup
	var decPat, expPat []byte
	group, scale, pct, frac, exp := false, 0, 0, false, false
	fillAt := -1
	digits, dot := false, false
	var pre, post strings.Builder
	place := (*[]byte)(nil)
	newGroup := func() {
		groups = append(groups, dgroup{})
		place = &groups[len(groups)-1].pat
	}
	for i, t := range sec.toks {
		switch t.kind {
		case 'd':
			digits = true
			if !dot && !exp && place == nil {
				newGroup()
			}
			if place != nil {
				*place = append(*place, t.d)
			}
		case '.':
			if digits && !dot {
				dot = true
				place = &decPat
			} else if !digits {
				pre.WriteString(".")
			} else {
				post.WriteString(".")
			}
		case ',':
			if digits && !exp {
				switch {
				case nextDigit(sec.toks, i, false):
					group = true
				case nextDigit(sec.toks, i, true):
				default:
					scale++
				}
			} else if digits {
				post.WriteString(",")
			} else {
				pre.WriteString(",")
			}
		case '%':
			pct++
			if digits {
				post.WriteString("%")
			} else {
				pre.WriteString("%")
			}
		case '/':
			frac = true
		case 'E':
			exp = true
			place = &expPat
		case 'f':
			if digits { // the fill has nothing to push right: a blank
				post.WriteString(" ")
			} else if fillAt < 0 {
				fillAt = pre.Len()
			}
		case 'l':
			if digits && !dot && !exp && place == &groups[len(groups)-1].pat && nextDigit(sec.toks, i, false) {
				groups[len(groups)-1].lit = t.t // a literal between two groups
				place = nil
			} else if digits {
				post.WriteString(t.t)
			} else {
				pre.WriteString(t.t)
			}
		}
	}
	if !digits && !frac && !exp { // nothing of the number shows
		return pre.String() + post.String()
	}
	switch {
	case frac:
		return fraction(v, sec, pre.String(), post.String())
	case exp:
		eTxt := ""
		for _, t := range sec.toks {
			if t.kind == 'E' {
				eTxt = t.t
			}
		}
		var intPat []byte
		for _, g := range groups {
			intPat = append(intPat, g.pat...)
		}
		return sci(v, sec, intPat, decPat, eTxt, pre.String(), post.String())
	}
	x := v
	for range pct {
		x *= 100
	}
	for range scale {
		x /= 1000
	}
	if math.IsInf(x, 0) {
		return "###"
	}
	s := roundDec(dec15(x), len(decPat))
	neg := s[0] == '-'
	if neg {
		s = s[1:]
	}
	ipAll, dp := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		ipAll, dp = s[:i], s[i+1:]
	}
	// split the integer digits over the groups, the last group taking the
	// digits of its own width, the first the rest
	var ip string
	if len(groups) == 0 {
		ip = ipAll
	} else {
		gs := make([]string, len(groups))
		rest := ipAll
		for k := len(groups) - 1; k > 0; k-- {
			w := len(groups[k].pat)
			take := min(w, len(rest))
			if take < w {
				take = w
			}
			if len(rest) < take {
				gs[k] = pad0(rest, w, groups[k].pat)
				rest = ""
			} else {
				gs[k] = rest[len(rest)-take:]
				rest = rest[:len(rest)-take]
			}
		}
		gs[0] = rest
		pat0 := groups[0].pat
		for len(gs[0]) < countByte(pat0, '0') {
			gs[0] = "0" + gs[0]
		}
		if q := countByte(pat0, '?'); q > len(gs[0]) {
			gs[0] = strings.Repeat(" ", q-len(gs[0])) + gs[0]
		}
		if group && len(gs[0]) > 3 {
			gs[0] = group3(gs[0])
		}
		for k := range gs {
			ip += gs[k]
			if groups[k].lit != "" {
				ip += groups[k].lit
			}
		}
	}
	dec := ""
	if len(decPat) > 0 {
		for len(dp) < len(decPat) {
			dp += "0"
		}
		end := len(decPat)
		for end > 0 && decPat[end-1] == '#' && dp[end-1] == '0' {
			end--
		}
		shown := []byte(dp[:end])
		for i := range shown {
			if decPat[i] == '?' && shown[i] == '0' {
				shown[i] = ' '
			}
		}
		dec = "." + string(shown) // the dot stays, even with nothing behind
	}
	if ipAll == "0" && len(decPat)+len(groups) > 0 && !slices.ContainsFunc(groups, func(g dgroup) bool { return countByte(g.pat, '0') > 0 }) {
		ip = "" // # shows no zero of its own
	}
	out := pre.String() + ip + dec + post.String()
	if fillAt >= 0 { // a tab stands where the fill was: the rest sits right
		out = out[:fillAt] + "\t" + out[fillAt:]
	}
	if neg {
		out = "-" + out
	}
	return out
}

// pad0 fills a group that ran out of digits, as its pattern asks.
func pad0(s string, w int, pat []byte) string {
	for len(s) < w {
		s = "0" + s
	}
	return s
}

func countByte(pat []byte, c byte) (n int) {
	for _, b := range pat {
		if b == c {
			n++
		}
	}
	return n
}

// nextDigit tells whether the comma at toks[i] has a digit placeholder behind
// it (grouping); with toDot, a dot behind it makes the comma literal.
func nextDigit(toks []nfTok, i int, toDot bool) bool {
	for _, u := range toks[i+1:] {
		switch {
		case u.kind == 'd':
			return !toDot
		case u.kind == '.' && toDot:
			return true
		case u.kind == 'l' || u.kind == ',' || u.kind == '%' || u.kind == '/' || u.kind == 'f':
		default:
			return false
		}
	}
	return false
}

func hasTok(sec *nfSect, kind byte) bool {
	for _, t := range sec.toks {
		if t.kind == kind {
			return true
		}
	}
	return false
}

func group3(s string) string {
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// sci renders scientific sections such as 0.00E+00 and ##0.0E+0.
func sci(v float64, sec *nfSect, intPat, decPat []byte, eTxt, pre, post string) string {
	mant, exp := v, 0
	if v != 0 {
		e := math.Floor(math.Log10(math.Abs(v)))
		if countByte(intPat, '#') >= 2 { // engineering: the exponent in threes
			e = math.Floor(e/3) * 3
		}
		exp = int(e)
		mant = v / math.Pow(10, e)
	}
	s := roundDec(dec15(mant), len(decPat))
	if strings.HasPrefix(s, "10") || strings.HasPrefix(s, "-10") { // rounding moved the point
		mant /= 10
		exp++
		s = roundDec(dec15(mant), len(decPat))
	}
	neg := s[0] == '-'
	if neg {
		s = s[1:]
	}
	ip, dp := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		ip, dp = s[:i], s[i+1:]
	}
	for len(ip) < countByte(intPat, '0') {
		ip = "0" + ip
	}
	for len(dp) < len(decPat) {
		dp += "0"
	}
	sign := "+"
	if exp < 0 {
		sign, exp = "-", -exp
	}
	es := strconv.Itoa(exp)
	min := 0
	for _, c := range eTxt[1:] {
		if c == '+' || c == '-' {
			continue
		}
		if c == '0' || c == '#' || c == '?' {
			min++
		}
	}
	for len(es) < min {
		es = "0" + es
	}
	out := ip
	if len(decPat) > 0 {
		out += "." + dp
	}
	out += "E" + sign + es
	if pre != "" {
		out = pre + out
	}
	if post != "" {
		out += post
	}
	if neg {
		out = "-" + out
	}
	return out
}

// fraction renders # ?/? sections.
func fraction(v float64, sec *nfSect, pre, post string) string {
	neg := v < 0
	if neg {
		v = -v
	}
	ip := math.Floor(v)
	fr := v - ip
	// placeholders of the integer part, then of the numerator (the run just
	// before the bar), then the denominator: a run of placeholders, or a
	// number written in the code
	bar := 0
	for i, t := range sec.toks {
		if t.kind == '/' {
			bar = i
			break
		}
	}
	numPat, denFixed := []byte{}, ""
	j := bar
	for j > 0 && sec.toks[j-1].kind == 'd' {
		j--
		numPat = append([]byte{sec.toks[j].d}, numPat...)
	}
	intPat := []byte{}
	for _, t := range sec.toks[:j] {
		if t.kind == 'd' {
			intPat = append(intPat, t.d)
		}
	}
	for _, t := range sec.toks[bar+1:] {
		if t.kind == 'l' && strings.Trim(t.t, "0123456789") == "" && t.t != "" {
			denFixed = t.t
		}
	}
	den := 0
	if denFixed != "" {
		den, _ = strconv.Atoi(denFixed)
		den = min(den, 1e9)
	} else {
		for range min(3, countByte(numPat, '?')+countByte(numPat, '0')+countByte(numPat, '#')) { // more would take long to look for
			den = den*10 + 9
		}
	}
	if den <= 0 {
		den = 1
	}
	if denFixed != "" && strings.HasSuffix(post, denFixed) {
		post = strings.TrimSuffix(post, denFixed)
	}
	post = strings.TrimPrefix(post, " ") // the separator space of the code
	num := int(math.Round(fr * float64(den)))
	if denFixed == "" {
		num, den = bestFrac(fr, den)
	}
	if num >= den { // 8/8 becomes 1
		ip++
		num = 0
	}
	var s string
	switch {
	case num == 0 && (denFixed == "" || len(intPat) > 0):
		s = strconv.FormatFloat(ip, 'f', 0, 64)
	case len(intPat) == 0: // no integer part of its own: improper
		s = strconv.FormatFloat(ip*float64(den)+float64(num), 'f', 0, 64) + "/" + strconv.Itoa(den)
	default:
		whole := strconv.FormatFloat(ip, 'f', 0, 64)
		if ip == 0 && !strings.ContainsRune(string(intPat), '0') {
			whole = "" // the # of the whole part shows nothing for zero
		}
		s = whole + " " + strconv.Itoa(num) + "/" + strconv.Itoa(den)
	}
	if len(intPat) == 0 && strings.ContainsRune(string(numPat), '#') {
		s = " " + s
	}
	if neg {
		s = "-" + s
	}
	return pre + s + post
}

// bestFrac gives the closest fraction num/den with den at most the limit.
func bestFrac(fr float64, limit int) (num, den int) {
	den, num = 1, int(math.Round(fr))
	best := math.Abs(fr - float64(num))
	for d := 2; d <= limit; d++ {
		n := int(math.Round(fr * float64(d)))
		if e := math.Abs(fr - float64(n)/float64(d)); e < best-1e-12 {
			best, num, den = e, n, d
		}
	}
	return num, den
}
