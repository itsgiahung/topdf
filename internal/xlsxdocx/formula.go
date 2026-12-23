package xlsxdocx

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Formulas are worked out for the rules of conditional formats, and for cells
// whose result the file lacks, as those that no spreadsheet program ever opened.
// compile knows the usual functions; a formula with anything else has no expr,
// and its rule is left out or its cell stays empty.

// value is a number, a text, a boolean, an error or nothing, by kind as in cell.
type value struct {
	kind byte
	num  float64
	str  string
}

// expr works a formula out for the cell at a row and a column.
type expr func(r, c int) value

func number(v float64) value { return value{kind: 'n', num: v} }
func text(s string) value    { return value{kind: 't', str: s} }

func boolean(b bool) value {
	if b {
		return value{kind: 'b', num: 1}
	}
	return value{kind: 'b'}
}

func valueOf(k *cell) value {
	if k == nil {
		return value{}
	}
	if k.kind == 't' || k.kind == 'e' {
		return value{kind: k.kind, str: textOf(k.runs)}
	}
	return value{kind: k.kind, num: k.num}
}

func (v value) truth() bool { return (v.kind == 'n' || v.kind == 'b') && v.num != 0 }

func (v value) number() (float64, bool) {
	if v.kind == 't' {
		return parseNum(strings.TrimSpace(v.str))
	}
	return v.num, v.kind != 'e'
}

func (v value) text() string {
	switch v.kind {
	case 'n':
		return dec15(v.num)
	case 'b':
		if v.num != 0 {
			return "TRUE"
		}
		return "FALSE"
	}
	return v.str
}

func compare(a value, sign string, b value) value {
	if a.kind == 'e' || b.kind == 'e' {
		return value{kind: 'e'}
	}
	if a.kind == 0 { // nothing counts as zero or as an empty text
		a.kind = b.kind
	}
	if b.kind == 0 {
		b.kind = a.kind
	}
	rank := map[byte]int{'n': 1, 't': 2, 'b': 3}
	d := rank[a.kind] - rank[b.kind]
	if d == 0 {
		if d = strings.Compare(strings.ToLower(a.str), strings.ToLower(b.str)); a.num < b.num {
			d = -1
		} else if a.num > b.num {
			d = 1
		}
	}
	switch sign {
	case "=":
		return boolean(d == 0)
	case "<>":
		return boolean(d != 0)
	case "<":
		return boolean(d < 0)
	case "<=":
		return boolean(d <= 0)
	case ">":
		return boolean(d > 0)
	}
	return boolean(d >= 0)
}

type parser struct {
	s        *sheet
	in       string
	row, col int // the cell that the formula is written for
	depth    int
	bad      bool
}

func (s *sheet) compile(formula string, row, col int) expr {
	p := &parser{s: s, in: strings.TrimPrefix(strings.TrimSpace(formula), "="), row: row, col: col}
	e := p.binary(0)
	if p.space(); p.bad || p.in != "" || e == nil {
		return nil
	}
	return e
}

func (p *parser) fail() expr {
	p.bad = true
	return func(int, int) value { return value{kind: 'e'} }
}

func (p *parser) space() { p.in = strings.TrimLeft(p.in, " \t\r\n") }

func (p *parser) take(s string) bool {
	p.space()
	rest, ok := strings.CutPrefix(p.in, s)
	if ok {
		p.in = rest
	}
	return ok
}

var levels = [][]string{{"<=", ">=", "<>", "=", "<", ">"}, {"&"}, {"+", "-"}, {"*", "/"}, {"^"}}

func (p *parser) binary(level int) expr {
	if level == len(levels) {
		return p.unary()
	}
	left := p.binary(level + 1)
next:
	for !p.bad {
		for _, sign := range levels[level] {
			if p.take(sign) {
				a, b := left, p.binary(level+1)
				left = func(r, c int) value { return operate(a(r, c), sign, b(r, c)) }
				if p.depth++; p.depth > 300 {
					return p.fail()
				}
				continue next
			}
		}
		break
	}
	return left
}

func operate(a value, sign string, b value) value {
	switch sign {
	case "&":
		return text(a.text() + b.text())
	case "+", "-", "*", "/", "^":
		x, ok := a.number()
		y, ok2 := b.number()
		if !ok || !ok2 || sign == "/" && y == 0 {
			return value{kind: 'e'}
		}
		return number(map[string]float64{"+": x + y, "-": x - y, "*": x * y, "/": x / y, "^": math.Pow(x, y)}[sign])
	}
	return compare(a, sign, b)
}

func (p *parser) unary() expr {
	if p.depth++; p.depth > 300 {
		return p.fail()
	}
	if p.take("-") {
		e := p.unary()
		return func(r, c int) value { return operate(number(0), "-", e(r, c)) }
	}
	if p.take("+") {
		return p.unary()
	}
	e := p.atom()
	for p.take("%") {
		a := e
		e = func(r, c int) value { return operate(a(r, c), "/", number(100)) }
	}
	return e
}

func (p *parser) atom() expr {
	p.space()
	switch {
	case p.in == "":
		return p.fail()
	case p.take("("):
		e := p.binary(0)
		if !p.take(")") {
			return p.fail()
		}
		return e
	case p.in[0] == '"':
		var b strings.Builder
		for i := 1; i < len(p.in); i++ {
			if p.in[i] != '"' {
				b.WriteByte(p.in[i])
			} else if i+1 < len(p.in) && p.in[i+1] == '"' {
				b.WriteByte('"')
				i++
			} else {
				p.in = p.in[i+1:]
				v := text(b.String())
				return func(int, int) value { return v }
			}
		}
		return p.fail()
	}
	i := 0
	for i < len(p.in) && (p.in[i]|0x20 >= 'a' && p.in[i]|0x20 <= 'z' || p.in[i] >= '0' && p.in[i] <= '9' || p.in[i] == '$' || p.in[i] == '.' || p.in[i] == '_') {
		i++
	}
	word := p.in[:i]
	p.in = p.in[i:]
	if v, ok := parseNum(word); ok && word[0] <= '9' {
		return func(int, int) value { return number(v) }
	}
	if p.take("(") {
		return p.call(strings.ToUpper(strings.TrimPrefix(word, "_xlfn.")))
	}
	switch strings.ToUpper(word) {
	case "TRUE":
		return func(int, int) value { return boolean(true) }
	case "FALSE":
		return func(int, int) value { return boolean(false) }
	}
	at, ok := p.reference(word)
	if !ok {
		return p.fail()
	}
	return func(r, c int) value {
		r, c = at(r, c)
		return p.s.value(r, c)
	}
}

func (s *sheet) value(r, c int) value {
	if s.open != nil {
		s.solve(r, c)
	}
	return valueOf(s.rows[r].cell(c))
}

// calculate fills in the results that the file lacks.
func (s *sheet) calculate() {
	for _, n := range s.order {
		for i := range s.rows[n].cells {
			if s.open == nil {
				return
			}
			s.solve(n, s.rows[n].cells[i].col)
		}
	}
	s.open = nil
}

// solve works out one cell, and first those that it needs. A formula that leads
// back to itself finds an empty cell there.
func (s *sheet) solve(r, c int) {
	formula, ok := s.open[[2]int{r, c}]
	if !ok || s.deep > 500 || s.b.work <= 0 {
		return
	}
	delete(s.open, [2]int{r, c})
	f := s.compile(formula, r, c)
	if f == nil {
		return
	}
	s.deep++
	v := f(r, c)
	s.deep--
	k := s.rows[r].cell(c)
	k.kind, k.num = v.kind, v.num
	if v.kind == 'e' && v.str == "" {
		v.str = "#VALUE!"
	}
	if k.runs = plain(v.str); v.kind == 't' && v.str == "" {
		k.kind = 0
	}
}

// reference reads "$A1": it moves along with the cell where there is no $.
func (p *parser) reference(word string) (func(r, c int) (int, int), bool) {
	fixedCol := strings.HasPrefix(word, "$")
	fixedRow := strings.Contains(strings.TrimPrefix(word, "$"), "$")
	col, row, ok := cellName(strings.ReplaceAll(word, "$", ""))
	if !ok || col == 0 || row == 0 {
		return nil, false
	}
	baseRow, baseCol := p.row, p.col
	return func(r, c int) (int, int) {
		if fixedRow {
			r = row
		} else {
			r += row - baseRow
		}
		if fixedCol {
			c = col
		} else {
			c += col - baseCol
		}
		return r, c
	}, true
}

// span reads "$A$1:$A$9" for the functions that take a range.
func (p *parser) span() func(r, c int) rect {
	p.space()
	i := strings.IndexAny(p.in, "),")
	if i < 0 {
		return nil
	}
	from, to, two := strings.Cut(strings.TrimSpace(p.in[:i]), ":")
	if !two { // one cell, or something to work out
		to = from
	}
	a, ok := p.reference(from)
	z, ok2 := p.reference(to)
	if !ok || !ok2 {
		return nil
	}
	p.in = p.in[i:]
	return func(r, c int) rect {
		r0, c0 := a(r, c)
		r1, c1 := z(r, c)
		return rect{r0, c0, r1, c1}
	}
}

func (p *parser) call(name string) expr {
	switch name {
	case "SUM", "MIN", "MAX", "AVERAGE", "COUNT", "COUNTA", "PRODUCT", "COUNTIF":
		return p.overall(name)
	case "SUBTOTAL": // shortcut: rows that a filter hides count too
		for i, name := range []string{"AVERAGE", "COUNT", "COUNTA", "MAX", "MIN", "PRODUCT", "", "", "SUM"} {
			if name != "" && (p.take(strconv.Itoa(i+1)+",") || p.take(strconv.Itoa(i+101)+",")) {
				return p.overall(name)
			}
		}
		return p.fail()
	}
	var args []expr
	for !p.take(")") {
		if len(args) > 0 && !p.take(",") || p.bad || len(args) > 30 {
			return p.fail()
		}
		args = append(args, p.binary(0))
	}
	f, known := functions[name]
	if name == "ROW" || name == "COLUMN" {
		if len(args) > 0 { // shortcut: of the cell itself, not of another
			return p.fail()
		}
		return func(r, c int) value {
			if name == "ROW" {
				return number(float64(r))
			}
			return number(float64(c))
		}
	}
	if !known || len(args) < f.least || len(args) > f.most {
		return p.fail()
	}
	return func(r, c int) value {
		v := make([]value, len(args), max(3, len(args))) // do may look at three
		for i, a := range args {
			v[i] = a(r, c)
			if v[i].kind == 'e' && !f.errors {
				return v[i]
			}
		}
		return f.do(v)
	}
}

// overall reads the functions that take ranges, and single values as well.
func (p *parser) overall(name string) expr {
	var spans []func(r, c int) rect
	var single []expr
	want := expr(func(int, int) value { return value{} })
	for more := true; more; more = p.take(",") {
		if len(spans)+len(single) > 100 {
			return p.fail()
		}
		if at := p.span(); at != nil {
			spans = append(spans, at)
		} else {
			single = append(single, p.binary(0))
		}
		if name == "COUNTIF" {
			if len(spans) != 1 || !p.take(",") {
				return p.fail()
			}
			want = p.binary(0)
			break
		}
	}
	if !p.take(")") || p.bad {
		return p.fail()
	}
	return func(r, c int) value {
		sum, product, low, high, count, all, same := 0.0, 1.0, math.Inf(1), math.Inf(-1), 0.0, 0.0, 0.0
		w, bad := want(r, c), false
		add := func(v value) {
			all++
			bad = bad || v.kind == 'e'
			if v.kind == 'n' {
				sum, product, low, high, count = sum+v.num, product*v.num, min(low, v.num), max(high, v.num), count+1
			}
			if name == "COUNTIF" && matches(v, w) {
				same++
			}
		}
		for _, at := range spans {
			a := at(r, c)
			p.s.finish(a)
			p.s.visit([]rect{a}, func(k *cell) { add(valueOf(k)) })
		}
		for _, e := range single {
			add(e(r, c))
		}
		if bad && !strings.HasPrefix(name, "COUNT") || name == "AVERAGE" && count == 0 {
			return value{kind: 'e'}
		}
		if count == 0 {
			low, high, product = 0, 0, 0
		}
		return number(map[string]float64{"SUM": sum, "MIN": low, "MAX": high, "AVERAGE": sum / max(1, count), "COUNT": count,
			"COUNTA": all, "PRODUCT": product, "COUNTIF": same}[name])
	}
}

// matches tests a value against a condition of COUNTIF, such as ">=5" or "yes".
func matches(v, want value) bool {
	sign := "="
	if want.kind == 't' {
		for _, s := range levels[0] {
			if rest, ok := strings.CutPrefix(want.str, s); ok {
				sign, want.str = s, rest
				break
			}
		}
		if x, ok := want.number(); ok {
			want = number(x)
		}
	}
	return compare(v, sign, want).truth() && (v.kind == want.kind || sign == "<>")
}

// finish works out the open formulas inside a range.
func (s *sheet) finish(a rect) {
	if len(s.open) == 0 {
		return
	}
	i, _ := slices.BinarySearch(s.order, a.r0)
	for ; i < len(s.order) && s.order[i] <= a.r1; i++ {
		r := s.rows[s.order[i]]
		for j := range r.cells {
			if s.b.work--; s.b.work > 0 && r.cells[j].col >= a.c0 && r.cells[j].col <= a.c1 {
				s.solve(r.n, r.cells[j].col)
			}
		}
	}
}

type function struct {
	least, most int
	errors      bool // takes errors as well
	do          func([]value) value
}

var functions = map[string]function{
	"NOT":      {1, 1, false, func(v []value) value { return boolean(!v[0].truth()) }},
	"ISERROR":  {1, 1, true, func(v []value) value { return boolean(v[0].kind == 'e') }},
	"ISNUMBER": {1, 1, true, func(v []value) value { return boolean(v[0].kind == 'n') }},
	"ISTEXT":   {1, 1, true, func(v []value) value { return boolean(v[0].kind == 't') }},
	"ISBLANK":  {1, 1, true, func(v []value) value { return boolean(v[0].kind == 0) }},
	"LEN":      {1, 1, false, func(v []value) value { return number(float64(utf8.RuneCountInString(v[0].text()))) }},
	"TRIM":     {1, 1, false, func(v []value) value { return text(strings.Join(strings.Fields(v[0].text()), " ")) }},
	"UPPER":    {1, 1, false, func(v []value) value { return text(strings.ToUpper(v[0].text())) }},
	"LOWER":    {1, 1, false, func(v []value) value { return text(strings.ToLower(v[0].text())) }},
	"LEFT":     {1, 2, false, func(v []value) value { return part(v, false) }},
	"RIGHT":    {1, 2, false, func(v []value) value { return part(v, true) }},
	"SEARCH":   {2, 2, false, func(v []value) value { return find(strings.ToLower(v[1].text()), strings.ToLower(v[0].text())) }},
	"FIND":     {2, 2, false, func(v []value) value { return find(v[1].text(), v[0].text()) }},
	"EXACT":    {2, 2, false, func(v []value) value { return boolean(v[0].text() == v[1].text()) }},
	"ABS":      {1, 1, false, func(v []value) value { return number(math.Abs(v[0].num)) }},
	"INT":      {1, 1, false, func(v []value) value { return number(math.Floor(v[0].num)) }},
	"TODAY":    {0, 0, false, func([]value) value { return number(math.Floor(now())) }},
	"NOW":      {0, 0, false, func([]value) value { return number(now()) }},
	"WEEKDAY":  {1, 2, false, func(v []value) value { return number(weekdayOf(v)) }},
	"AND": {1, 30, false, func(v []value) value {
		for _, x := range v {
			if !x.truth() {
				return boolean(false)
			}
		}
		return boolean(true)
	}},
	"OR": {1, 30, false, func(v []value) value {
		for _, x := range v {
			if x.truth() {
				return boolean(true)
			}
		}
		return boolean(false)
	}},
	"IF": {2, 3, true, func(v []value) value {
		switch {
		case v[0].kind == 'e':
			return v[0]
		case v[0].truth():
			return v[1]
		case len(v) == 2:
			return boolean(false)
		}
		return v[2]
	}},
	"IFERROR": {2, 2, true, func(v []value) value {
		if v[0].kind == 'e' {
			return v[1]
		}
		return v[0]
	}},
	"MOD": {2, 2, false, func(v []value) value {
		if v[1].num == 0 {
			return value{kind: 'e'}
		}
		return number(v[0].num - v[1].num*math.Floor(v[0].num/v[1].num))
	}},
}

func part(v []value, end bool) value {
	n := 1
	if len(v) == 2 {
		if math.IsNaN(v[1].num) {
			return value{kind: 'e'}
		}
		n = int(max(0, min(maxText, v[1].num)))
	}
	s := []rune(v[0].text())
	if n = min(n, len(s)); end {
		return text(string(s[len(s)-n:]))
	}
	return text(string(s[:n]))
}

func find(in, what string) value {
	i := strings.Index(in, what)
	if i < 0 {
		return value{kind: 'e'}
	}
	return number(float64(utf8.RuneCountInString(in[:i]) + 1))
}

// now is the date and time as the 1900 system counts them.
func now() float64 {
	t := time.Now()
	_, off := t.Zone()
	return float64(t.Unix()+int64(off))/86400 + 25569
}

func weekdayOf(v []value) float64 {
	d := math.Mod(math.Floor(v[0].num)-1, 7) // 0 is Sunday
	if len(v) == 2 && v[1].num == 2 {
		d = math.Mod(d+6, 7)
	}
	return d + 1
}
