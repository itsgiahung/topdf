package odsxlsx

import (
	"strconv"
	"strings"
)

// dataCode turns an ODF data style into the Excel format code that shows the
// same thing. It gives "" for General.
func (b *book) dataCode(name string) string {
	if code, ok := b.codes[name]; ok {
		return code
	}
	b.codes[name] = "" // a style:map that leads back here finds nothing
	st := b.data[name]
	if st == nil {
		return ""
	}
	code := b.styleCode(st)
	b.codes[name] = code
	return code
}

func (b *book) styleCode(st *el) string {
	switch st.name {
	case "boolean-style":
		return "" // Excel writes TRUE and FALSE on its own
	case "date-style", "time-style":
		return b.dateCode(st)
	}
	base := b.section(st)
	var cond []string
	by := map[string]string{}
	for _, m := range st.all("map") {
		c := mapCond(m.attr("condition"))
		if c == "" || len(cond) >= 3 {
			continue
		}
		if code := b.dataCode(m.attr("apply-style-name")); code != "" {
			cond = append(cond, c+code)
			by[c] = code
		}
	}
	// The usual maps are the places of Excel's sections. Written with their
	// conditions, a negative number would get a second minus.
	pos, neg, zero := by["[>0]"], by["[<0]"], by["[=0]"]
	text := st.name == "text-style"
	switch {
	case pos != "" && neg != "" && len(cond) == len(by) && (len(by) == 2 || len(by) == 3 && zero != ""):
		sections := []string{pos, neg, zero}
		if zero == "" {
			sections[2] = base
		}
		if text {
			sections = append(sections, base)
		}
		return strings.Join(sections, ";")
	case text:
		return "@"
	case len(cond) == 1 && by["[>=0]"] != "":
		return by["[>=0]"] + ";" + base
	}
	return strings.Join(append(cond[:min(len(cond), 2)], base), ";")
}

// mapCond turns an ODF condition into an Excel section condition.
func mapCond(cond string) string {
	for _, op := range [...]string{"<=", ">=", "<>", "<", ">", "="} {
		if i := strings.Index(cond, "value()"+op); i >= 0 {
			v := strings.TrimSpace(cond[i+len("value()")+len(op):])
			if f, ok := num(strings.TrimSuffix(v, ")")); ok {
				return "[" + op + trimZero(f) + "]"
			}
		}
	}
	return ""
}

func trimZero(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	return s
}

// section writes one section of a numeric style.
func (b *book) section(st *el) string {
	var out strings.Builder
	pct := st.name == "percentage-style"
	for _, k := range st.kids {
		switch k.name {
		case "text":
			before, after, sign := strings.Cut(k.content(), "%")
			if out.WriteString(quote(before)); pct && sign {
				out.WriteString("%")
			} else if sign {
				out.WriteString(quote("%"))
			}
			out.WriteString(quote(after))
		case "text-content":
			out.WriteString("@")
		case "currency-symbol":
			out.WriteString(quote(k.allText()))
		case "number":
			out.WriteString(numberPattern(k))
		case "scientific-number":
			out.WriteString(sciPattern(k))
		case "fraction":
			out.WriteString(fractionPattern(k))
		case "fill-character":
			if c := k.content(); c != "" {
				out.WriteString("*" + string([]rune(c)[:1]))
			}
		case "text-properties":
			if c := colorNames[colour(k.attr("color"))]; c != "" {
				out.WriteString("[" + c + "]")
			}
		case "embedded-text":
			out.WriteString(quote(k.content()))
		}
	}
	return out.String()
}

// colorNames are the colours that a format code has words for.
var colorNames = map[string]string{"000000": "Black", "0000FF": "Blue", "00FFFF": "Cyan", "00FF00": "Green", "008000": "Green",
	"FF00FF": "Magenta", "FF0000": "Red", "FFFFFF": "White", "FFFF00": "Yellow"}

// quote makes a literal of a format code.
func quote(s string) string {
	if s == "" {
		return ""
	}
	return `"` + strings.ReplaceAll(s, `"`, `"\""`) + `"`
}

// digits reads how many digits a number has; a reader shows no more than 30.
func digits(k *el, name string, usual int) int { return min(k.intAttr(name, usual), 30) }

func numberPattern(k *el) string {
	dec := digits(k, "decimal-places", 0)
	min := digits(k, "min-integer-digits", 1)
	minDec := digits(k, "min-decimal-places", dec)
	group := k.flagAttr("grouping", false)
	if !k.has("decimal-places") && !group && min == 1 {
		return "General"
	}
	var b strings.Builder
	if group {
		b.WriteString("#,##")
	}
	// digits that stay blank when unused, as in the "-??" of accounting
	blank := k.intAttr("max-blank-integer-digits", 0)
	if blank > 30 {
		blank = 30
	}
	if b.WriteString(strings.Repeat("?", blank)); min > blank {
		b.WriteString(strings.Repeat("0", min-blank))
	} else if min == 0 {
		b.WriteString("#")
	}
	if dec > 0 {
		b.WriteString(".")
		if minDec < dec { // the last places only show when they are used
			b.WriteString(strings.Repeat("0", max(0, minDec)))
			b.WriteString(strings.Repeat("#", dec-minDec))
		} else {
			b.WriteString(strings.Repeat("0", dec))
		}
	}
	return b.String()
}

func sciPattern(k *el) string {
	dec := digits(k, "decimal-places", 2)
	min := digits(k, "min-integer-digits", 1)
	exp := digits(k, "min-exponent-digits", 1)
	interval := k.intAttr("exponent-interval", 1)
	var b strings.Builder
	if interval >= 3 { // engineering: exponents in threes
		b.WriteString("##")
	}
	b.WriteString(strings.Repeat("0", max(1, min)))
	if dec > 0 {
		b.WriteString("." + strings.Repeat("0", dec))
	}
	b.WriteString("E+" + strings.Repeat("0", max(1, exp)))
	return b.String()
}

func fractionPattern(k *el) string {
	min := digits(k, "min-integer-digits", 0)
	num := digits(k, "min-numerator-digits", 1)
	den := k.intAttr("denominator-value", 0)
	var b strings.Builder
	if min > 0 {
		b.WriteString(strings.Repeat("0", min) + " ")
	}
	if num >= 2 {
		b.WriteString(strings.Repeat("?", num))
	} else {
		b.WriteString("?")
	}
	b.WriteString("/")
	if den > 0 {
		b.WriteString(strconv.Itoa(den))
	} else {
		b.WriteString("?")
	}
	return b.String()
}

// dateCode writes the Excel code of a date or time style.
func (b *book) dateCode(st *el) string {
	var out strings.Builder
	style := func(k *el, long, short string) string {
		if k.attr("style") == "long" {
			return long
		}
		return short
	}
	// only the first time field of a duration counts on past its wrap
	elapsed := st.attr("truncate-on-overflow") == "false"
	for _, k := range st.kids {
		switch k.name {
		case "text":
			out.WriteString(quote(k.content()))
		case "day":
			out.WriteString(style(k, "dd", "d"))
		case "month":
			if k.flagAttr("textual", false) {
				out.WriteString(style(k, "mmmm", "mmm"))
			} else {
				out.WriteString(style(k, "mm", "m"))
			}
		case "year":
			if k.attr("style") == "long" {
				out.WriteString("yyyy")
			} else {
				out.WriteString("yy")
			}
		case "day-of-week":
			out.WriteString(style(k, "dddd", "ddd"))
		case "hours":
			out.WriteString(elapsedSwitch(style(k, "hh", "h"), &elapsed, "h"))
		case "minutes":
			out.WriteString(elapsedSwitch(style(k, "mm", "m"), &elapsed, "m"))
		case "seconds":
			s := style(k, "ss", "s")
			if dec := digits(k, "decimal-places", 0); dec > 0 {
				s += "." + strings.Repeat("0", min(dec, 9))
			}
			out.WriteString(elapsedSwitch(s, &elapsed, "s"))
		case "am-pm":
			out.WriteString("AM/PM")
		case "text-properties":
			if c := colorNames[colour(k.attr("color"))]; c != "" {
				out.WriteString("[" + c + "]")
			}
		}
	}
	return out.String()
}

// elapsedSwitch makes the first hours, minutes or seconds of a duration count
// on past its wrap; the fields after it keep their own zero.
func elapsedSwitch(code string, elapsed *bool, unit string) string {
	if !*elapsed {
		return code
	}
	*elapsed = false
	return "[" + strings.Repeat(unit, len(code)) + "]"
}
