package xlsxdocx

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// builtIn are the number formats of ids 0 to 49, as Excel has them.
var builtIn = [50]string{
	"General", "0", "0.00", "#,##0", "#,##0.00", "$#,##0_);($#,##0)", "$#,##0_);[Red]($#,##0)",
	"$#,##0.00_);($#,##0.00)", "$#,##0.00_);[Red]($#,##0.00)", "0%", "0.00%", "0.00E+00",
	"# ?/?", "# ??/??", "m/d/yyyy", "d-mmm-yy", "d-mmm", "mmm-yy", "h:mm AM/PM", "h:mm:ss AM/PM",
	"h:mm", "h:mm:ss", "m/d/yyyy h:mm",
	"", "", "", "", "", "", "", "", "", "", "", "", "", "",
	"#,##0 ;(#,##0)", "#,##0 ;[Red](#,##0)", "#,##0.00;(#,##0.00)", "#,##0.00;[Red](#,##0.00)",
	`_-* #,##0_-;-* #,##0_-;_-* "-"_-;_-@_-`, `_-* #,##0.00_-;-* #,##0.00_-;_-* "-"??_-;_-@_-`,
	`_-* #,##0_-;-* #,##0_-;_-* "-"_-;_-@_-`, `_-* #,##0.00_-;-* #,##0.00_-;_-* "-"??_-;_-@_-`,
	"mm:ss", "[h]:mm:ss", "mmss.0", "##0.0E+0", "@",
}

// nfTok is one piece of a section of a number format.
type nfTok struct {
	kind byte   // d digit, l literal, f fill, . dot, , comma, % percent, E exponent, / fraction, @ text, g general, t date
	d    byte   // the digit placeholder for 'd'
	t    string // literal text or date code
}

// nfSect is one section of a number format, separated by ';'.
type nfSect struct {
	op         byte    // condition '<' '>' '=' 'L' (<=) 'G' (>=) '!' (<>), 0 for none
	val        float64 // operand of the condition
	color      string  // RRGGBB, or "" when the section names none
	toks       []nfTok
	date       bool // holds date tokens
	text       bool // holds @
	vietnamese bool // [$-42A]: Vietnamese month and day names
}

// numFmt is a parsed number format code.
type numFmt struct {
	sects []*nfSect
	d1904 bool // the workbook counts days since 1904
}

// parseNumFmt turns a code into sections; a broken code formats nothing.
func parseNumFmt(code string) *numFmt {
	nf := &numFmt{}
	for _, part := range splitTop(code) {
		if s := parseSect(part); s != nil {
			nf.sects = append(nf.sects, s)
		}
	}
	if len(nf.sects) == 0 {
		nf.sects = []*nfSect{{}}
	}
	return nf
}

// splitTop splits at ';' outside quotes and brackets.
func splitTop(code string) (out []string) {
	depth, quote, last := 0, byte(0), 0
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\\':
			i++
		case c == '"':
			quote = c
		case c == '[':
			depth++
		case c == ']':
			if depth > 0 {
				depth--
			}
		case c == ';' && depth == 0:
			out = append(out, code[last:i])
			last = i + 1
		}
	}
	return append(out, code[last:])
}

var nfColors = map[string]string{
	"black": "000000", "blue": "0000FF", "cyan": "00FFFF", "green": "008000",
	"magenta": "FF00FF", "red": "FF0000", "white": "FFFFFF", "yellow": "FFFF00",
}

// parseSect reads one section: conditions, colours and locales first.
func parseSect(s string) *nfSect {
	sec := &nfSect{}
	for strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s, ']')
		if end < 0 {
			break
		}
		inner := s[1:end]
		if isElapsed(inner) {
			break // an elapsed time is part of the body, not a header
		}
		s = s[end+1:]
		low := strings.ToLower(inner)
		switch {
		case inner == "":
		case inner[0] == '$': // [$USD-409]: the currency part is literal text
			sec.vietnamese = strings.HasSuffix(low, "-42a")
			if cur := currencyOf(inner); cur != "" {
				sec.toks = append(sec.toks, nfTok{'l', 0, cur})
			}
		case inner[0] == '-': // [-42A]: a locale marker on its own
			sec.vietnamese = low == "-42a"
		case strings.ContainsAny(inner[:1], "<>=!"):
			sec.op, sec.val = parseCond(inner)
		case nfColors[low] != "":
			sec.color = nfColors[low]
		case strings.HasPrefix(low, "color"):
			if n, err := strconv.Atoi(strings.TrimSpace(low[5:])); err == nil {
				sec.color = indexedColor(n+7, nil)
			}
		}
	}
	readToks(s, sec)
	return sec
}

func parseCond(s string) (byte, float64) {
	var op byte
	i := 0
	switch {
	case strings.HasPrefix(s, "<>"):
		op, i = '!', 2
	case strings.HasPrefix(s, "<="):
		op, i = 'L', 2
	case strings.HasPrefix(s, ">="):
		op, i = 'G', 2
	case len(s) > 0 && (s[0] == '<' || s[0] == '>' || s[0] == '='):
		op, i = s[0], 1
	default:
		return 0, 0
	}
	if i < len(s) && s[i] == '=' && op != '!' && op != 'L' && op != 'G' {
		i++
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(s[i:]), 64)
	return op, v
}

func currencyOf(s string) string {
	if i := strings.LastIndexByte(s, '-'); i > 0 {
		return s[1:i]
	}
	return strings.TrimPrefix(s, "$")
}

// readToks splits the body of a section into tokens.
func readToks(s string, sec *nfSect) {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '"':
			q := strings.IndexByte(s[i+1:], c)
			if q < 0 {
				sec.toks = append(sec.toks, nfTok{'l', 0, s[i+1:]})
				i = len(s)
			} else {
				sec.toks = append(sec.toks, nfTok{'l', 0, s[i+1 : i+1+q]})
				i += q + 2
			}
		case c == '\\' && i+1 < len(s):
			_, n := utf8.DecodeRuneInString(s[i+1:])
			sec.toks = append(sec.toks, nfTok{'l', 0, s[i+1 : i+1+n]})
			i += 1 + n
		case c == '_' && i+1 < len(s):
			_, n := utf8.DecodeRuneInString(s[i+1:])
			sec.toks = append(sec.toks, nfTok{'l', 0, " "})
			i += 1 + n
		case c == '*' && i+1 < len(s):
			_, n := utf8.DecodeRuneInString(s[i+1:])
			sec.toks = append(sec.toks, nfTok{'f', 0, s[i+1 : i+1+n]})
			i += 1 + n
		case c == '*' && i+1 == len(s):
			sec.toks = append(sec.toks, nfTok{'f', 0, " "})
			i++
		case c == '@':
			sec.text = true
			sec.toks = append(sec.toks, nfTok{'@', 0, ""})
			i++
		case len(s) >= i+7 && strings.EqualFold(s[i:i+7], "General"):
			sec.toks = append(sec.toks, nfTok{'g', 0, ""})
			i += 7
		case (c == 'A' || c == 'a') && strings.HasPrefix(strings.ToLower(s[i:]), "am/pm"):
			sec.toks = append(sec.toks, nfTok{'t', 0, "AM"})
			sec.date = true
			i += 5
		case (c == 'A' || c == 'a') && strings.HasPrefix(strings.ToLower(s[i:]), "a/p"):
			sec.toks = append(sec.toks, nfTok{'t', 0, "A/P"})
			sec.date = true
			i += 3
		case c == '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				i = len(s)
			} else {
				if code := s[i+1 : i+end]; isElapsed(code) {
					sec.toks = append(sec.toks, nfTok{'t', 0, "[" + code + "]"})
					sec.date = true
				} else if cur := currencyOf(code); cur != "" && code[0] == '$' {
					sec.toks = append(sec.toks, nfTok{'l', 0, cur})
				}
				i += end + 1
			}
		case c == '/' && sec.hasFrac():
			sec.toks = append(sec.toks, nfTok{'/', 0, ""})
			i++
		case c == 'E' || c == 'e':
			if n := expLen(s, i); n > 0 {
				sec.toks = append(sec.toks, nfTok{'E', 0, s[i : i+n]})
				i += n
			} else {
				sec.toks = append(sec.toks, nfTok{'l', 0, s[i : i+1]})
				i++
			}
		case c == ',' && sec.date:
			sec.toks = append(sec.toks, nfTok{'l', 0, ","})
			i++
		case c == '.' || c == ',' || c == '%':
			sec.toks = append(sec.toks, nfTok{c, 0, ""})
			i++
		case c == '0' || c == '#' || c == '?':
			sec.toks = append(sec.toks, nfTok{'d', c, ""})
			i++
		case isDateLetter(c):
			n := 1
			for i+n < len(s) && s[i+n] == c {
				n++
			}
			sec.toks = append(sec.toks, nfTok{'t', byte(min(n, 5)), string(c)})
			sec.date = true
			i += n
		default:
			sec.toks = append(sec.toks, nfTok{'l', 0, s[i : i+1]})
			i++
		}
	}
}

func isElapsed(code string) bool {
	if len(code) == 0 || !strings.ContainsRune("hHmMsS", rune(code[0])) {
		return false
	}
	for i := 1; i < len(code); i++ {
		c := code[i] | 0x20 // lower case
		if c != (code[0] | 0x20) {
			return false
		}
	}
	return true
}

// hasFrac tells whether a '/' is a fraction bar: a digit placeholder before it.
func (s *nfSect) hasFrac() bool {
	for _, t := range s.toks {
		if t.kind == 'd' {
			return true
		}
		if t.kind == '/' {
			return false
		}
	}
	return false
}

func expLen(s string, i int) int {
	j := i + 1
	if j < len(s) && (s[j] == '+' || s[j] == '-') {
		j++
	}
	n := 0
	for j < len(s) && (s[j] == '0' || s[j] == '#' || s[j] == '?') {
		j++
		n++
	}
	if n > 0 {
		return j - i
	}
	return 0
}

func isDateLetter(c byte) bool {
	switch c {
	case 'y', 'Y', 'm', 'M', 'd', 'D', 'h', 'H', 's', 'S':
		return true
	}
	return false
}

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
