package xlsxdocx

import (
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
