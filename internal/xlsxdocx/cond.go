package xlsxdocx

import (
	"math"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// condRule is one rule of a conditional format.
type condRule struct {
	kind     string
	where    []rect
	priority int64
	stop     bool
	dxf      int
	holds    func(k *cell, r, c int) bool // for all but colour scales and bars
	points   []float64                    // of a scale or a bar
	colors   []string

	icons             string // of an icon set
	strict            []bool // the point itself is not enough
	reverse, iconOnly bool
}

func (s *sheet) readConds(root *ooxml.Node) {
	for _, cf := range root.All("conditionalFormatting") {
		where := rects(cf.Attr("sqref"))
		if len(where) == 0 {
			continue
		}
		for _, n := range cf.All("cfRule") {
			if len(s.conds) == 500 {
				return
			}
			c := &condRule{kind: n.Attr("type"), where: where, priority: n.Int("priority", 0), stop: n.Bool("stopIfTrue", false), dxf: int(n.Int("dxfId", -1))}
			if s.prepare(c, n) {
				s.conds = append(s.conds, c)
			}
		}
	}
	slices.SortStableFunc(s.conds, func(a, b *condRule) int { return int(a.priority - b.priority) })
}

// prepare gives false for a rule that this package does not understand.
func (s *sheet) prepare(c *condRule, n *ooxml.Node) bool {
	base := c.where[0]
	var formulas []expr
	for _, f := range n.All("formula") {
		formulas = append(formulas, s.compile(f.Text, base.r0, base.c0))
	}
	formula := func(i int) expr {
		if i < len(formulas) {
			return formulas[i]
		}
		return nil
	}
	switch c.kind {
	case "colorScale", "dataBar":
		kind := n.Kid(c.kind)
		for _, k := range kind.All("color") {
			c.colors = append(c.colors, s.b.st.color(k))
		}
		values := s.numbers(c.where)
		for _, k := range kind.All("cfvo") {
			c.points = append(c.points, point(k, values))
		}
		return len(values) > 0 && len(c.colors) > 0 && len(c.points) >= 2 && (c.kind == "dataBar" || len(c.colors) == len(c.points))
	case "iconSet":
		kind := n.Kid("iconSet")
		c.icons = or(kind.Attr("iconSet"), "3TrafficLights1")
		c.reverse, c.iconOnly = kind.Bool("reverse", false), !kind.Bool("showValue", true)
		values := s.numbers(c.where)
		if len(values) == 0 {
			return false
		}
		for _, k := range kind.All("cfvo") {
			v := point(k, values)
			if k.Attr("type") == "formula" {
				if f := s.compile(k.Val(), base.r0, base.c0); f != nil {
					v, _ = f(base.r0, base.c0).number()
				}
			}
			c.points = append(c.points, v)
			c.strict = append(c.strict, !k.Bool("gte", true))
		}
		return len(c.points) >= 3 && len(c.points) <= 5
	case "top10":
		values := s.numbers(c.where)
		if len(values) == 0 {
			return false
		}
		rank := max(1, int(n.Int("rank", 10)))
		if n.Bool("percent", false) {
			rank = max(1, len(values)*min(100, rank)/100)
		}
		rank = min(rank, len(values))
		if n.Bool("bottom", false) {
			edge := values[rank-1]
			c.holds = func(k *cell, _, _ int) bool { return k != nil && k.kind == 'n' && k.num <= edge }
		} else {
			edge := values[len(values)-rank]
			c.holds = func(k *cell, _, _ int) bool { return k != nil && k.kind == 'n' && k.num >= edge }
		}
	case "aboveAverage":
		values := s.numbers(c.where)
		if len(values) == 0 {
			return false
		}
		sum, off := 0.0, 0.0
		for _, v := range values {
			sum += v
		}
		mean := sum / float64(len(values))
		for _, v := range values {
			off += (v - mean) * (v - mean)
		}
		by := math.Sqrt(off/float64(len(values))) * float64(n.Int("stdDev", 0))
		above, equal := n.Bool("aboveAverage", true), n.Bool("equalAverage", false)
		c.holds = func(k *cell, _, _ int) bool {
			if k == nil || k.kind != 'n' {
				return false
			}
			if above {
				return k.num > mean+by || equal && k.num == mean
			}
			return k.num < mean-by || equal && k.num == mean
		}
	case "duplicateValues", "uniqueValues":
		count := map[value]int{}
		s.visit(c.where, func(k *cell) { count[valueOf(k)]++ })
		unique := c.kind == "uniqueValues"
		c.holds = func(k *cell, _, _ int) bool {
			return k != nil && k.kind != 0 && (count[valueOf(k)] == 1) == unique
		}
	case "cellIs":
		first, second, op := formula(0), formula(1), n.Attr("operator")
		between := op == "between" || op == "notBetween"
		sign := map[string]string{"lessThan": "<", "lessThanOrEqual": "<=", "equal": "=", "notEqual": "<>", "greaterThanOrEqual": ">=", "greaterThan": ">"}[op]
		if first == nil || between && second == nil || !between && sign == "" {
			return false
		}
		c.holds = func(k *cell, r, col int) bool {
			v := valueOf(k)
			if !between {
				return compare(v, sign, first(r, col)).truth()
			}
			a, z := first(r, col), second(r, col)
			if compare(a, ">", z).truth() {
				a, z = z, a
			}
			return (compare(v, ">=", a).truth() && compare(v, "<=", z).truth()) == (op == "between")
		}
	default:
		if f := formula(0); f != nil { // Excel writes one for every other kind
			c.holds = func(_ *cell, r, col int) bool { return f(r, col).truth() }
			return true
		}
		text := strings.ToLower(n.Attr("text"))
		test := map[string]func(string) bool{
			"containsText":    func(v string) bool { return strings.Contains(v, text) },
			"notContainsText": func(v string) bool { return !strings.Contains(v, text) },
			"beginsWith":      func(v string) bool { return strings.HasPrefix(v, text) },
			"endsWith":        func(v string) bool { return strings.HasSuffix(v, text) },
		}[c.kind]
		if test == nil || text == "" {
			return false
		}
		c.holds = func(k *cell, _, _ int) bool { return test(strings.ToLower(valueOf(k).text())) }
	}
	return true
}

// icon gives which icon of its set a number gets, from the lowest.
func (c *condRule) icon(v float64) int {
	at := 0
	for i := 1; i < len(c.points); i++ {
		if v > c.points[i] || v == c.points[i] && !c.strict[i] {
			at = i
		}
	}
	if c.reverse {
		at = len(c.points) - 1 - at
	}
	return at
}

// point is where a colour of a scale stands among the sorted values.
func point(n *ooxml.Node, values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	low, high := values[0], values[len(values)-1]
	v, _ := parseNum(n.Val())
	switch n.Attr("type") {
	case "num", "formula":
		return v
	case "percent":
		return low + (high-low)*v/100
	case "percentile":
		return values[int(max(0, min(1, v/100))*float64(len(values)-1)+.5)]
	case "max", "autoMax":
		return high
	}
	return low
}

// visit goes over the cells of ranges, as long as there is work left.
func (s *sheet) visit(where []rect, do func(*cell)) {
	for _, a := range where {
		i, _ := slices.BinarySearch(s.order, a.r0)
		for ; i < len(s.order) && s.order[i] <= a.r1; i++ {
			r := s.rows[s.order[i]]
			for j := range r.cells {
				if s.b.work--; s.b.work < 0 {
					return
				}
				if k := &r.cells[j]; k.kind != 0 && k.col >= a.c0 && k.col <= a.c1 {
					do(k)
				}
			}
		}
	}
}

func (s *sheet) numbers(where []rect) (out []float64) {
	s.visit(where, func(k *cell) {
		if k.kind == 'n' {
			out = append(out, k.num)
		}
	})
	slices.Sort(out)
	return out
}

// look is a cell as it prints.
type look struct {
	xf
	font   font
	fill   string
	border border
	bar    float64 // length of its data bar, from 0 to 1
	barRGB string

	icons    string // name of an icon set, "" for none
	iconAt   int    // of a set with iconsIn icons, from the lowest
	iconsIn  int
	iconOnly bool // the number is not shown
}

func (s *sheet) look(r *row, n, c int) look {
	x := s.b.st.at(s.styleOf(r, c))
	l := look{xf: x, font: s.b.st.fontAt(x.font), fill: s.b.st.fillAt(x.fill), border: s.b.st.borderAt(x.border)}
	for _, t := range s.tables {
		if t.has(n, c) {
			t.paint(&l, n, c)
		}
	}
	var fill, color bool
	k := r.cell(c)
	for _, rule := range s.conds {
		if !slices.ContainsFunc(rule.where, func(a rect) bool { return a.has(n, c) }) {
			continue
		}
		if s.b.work--; s.b.work < 0 {
			break
		}
		if rule.holds == nil {
			if k == nil || k.kind != 'n' {
				continue
			}
			if rule.kind == "iconSet" {
				if l.icons == "" {
					l.icons, l.iconAt, l.iconsIn, l.iconOnly = rule.icons, rule.icon(k.num), len(rule.points), rule.iconOnly
				}
			} else if rule.kind == "dataBar" {
				if low, high := rule.points[0], rule.points[1]; high > low {
					l.bar, l.barRGB = max(0, min(1, (k.num-low)/(high-low))), rule.colors[0]
				}
			} else if !fill {
				l.fill, fill = rule.shade(k.num), true
			}
			continue
		}
		if !rule.holds(k, n, c) {
			continue
		}
		if rule.dxf >= 0 && rule.dxf < len(s.b.st.dxfs) {
			d := s.b.st.dxfs[rule.dxf]
			if d.fill != "" && !fill {
				l.fill, fill = d.fill, true
			}
			if d.color != "" && !color {
				l.font.color, color = d.color, true
			}
			if d.bold != 0 {
				l.font.bold = d.bold > 0
			}
			if d.italic != 0 {
				l.font.italic = d.italic > 0
			}
			if d.thru != 0 {
				l.font.strike = d.thru > 0
			}
			if d.line != "" {
				l.font.underline = d.line
			}
			for i, b := range d.border {
				if b.style != "" {
					l.border[i] = b
				}
			}
		}
		if rule.stop {
			break
		}
	}
	return l
}

// shade is the colour of a number between the points of a colour scale.
func (c *condRule) shade(v float64) string {
	last := len(c.points) - 1
	for i := range last {
		if a, z := c.points[i], c.points[i+1]; v <= z || i == last-1 {
			if z <= a {
				return c.colors[i+1]
			}
			return mix(c.colors[i+1], c.colors[i], max(0, min(1, (v-a)/(z-a))))
		}
	}
	return ""
}

// table is a range with one of the styles that come with Excel.
type table struct {
	rect
	kind              string // Light, Medium, Dark
	variant           int
	accent, second    string // second: of the header of Dark 9 to 11
	header, totals    bool
	bands, colBands   bool
	firstCol, lastCol bool
}

func (s *sheet) readTable(part string) {
	n, err := s.b.f.XML(part)
	where := rects(n.Attr("ref"))
	if err != nil || len(where) != 1 || len(s.tables) == 200 {
		return
	}
	info := n.Kid("tableStyleInfo")
	t := table{rect: where[0], header: n.Int("headerRowCount", 1) > 0, totals: n.Int("totalsRowCount", 0) > 0,
		bands: info.Bool("showRowStripes", false), colBands: info.Bool("showColumnStripes", false),
		firstCol: info.Bool("showFirstColumn", false), lastCol: info.Bool("showLastColumn", false)}
	names := [7]string{"dk1", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6"}
	for kind, most := range map[string]int{"Light": 21, "Medium": 28, "Dark": 11} {
		num, ok := strings.CutPrefix(info.Attr("name"), "TableStyle"+kind)
		if !ok {
			continue
		}
		v, _ := parseNum(num)
		i := int(v)
		if i < 1 || i > most {
			return
		}
		t.kind, t.variant = kind, (i-1)/7
		t.accent = s.b.theme.Colors[names[(i-1)%7]]
		if kind == "Dark" && i > 7 { // body in one accent under a header in the next
			t.accent = s.b.theme.Colors[names[[4]int{0, 1, 3, 5}[i-8]]]
			t.second = s.b.theme.Colors[names[[4]int{0, 2, 4, 6}[i-8]]]
		}
		s.tables = append(s.tables, t)
	}
}

// paint gives a cell the style of its table, below what the cell has itself.
// shortcut: the looks that people use; some of the others look like the nearest.
func (t table) paint(l *look, r, c int) {
	head, foot := t.header && r == t.r0, t.totals && r == t.r1
	first := t.r0
	if t.header {
		first++
	}
	body := !head && !foot
	band := body && (t.bands && (r-first)%2 == 0 || t.colBands && (c-t.c0)%2 == 0)
	side1 := !head && (t.firstCol && c == t.c0 || t.lastCol && c == t.c1) // a column that stands out
	bold := head || foot || t.firstCol && c == t.c0 || t.lastCol && c == t.c1
	fill, text := "", ""
	edge := side{"thin", t.accent}
	var b border
	switch t.kind {
	case "Light":
		if t.variant == 1 { // a filled header in a frame
			if head {
				fill, text = t.accent, "FFFFFF"
			}
			b[1], b[3] = edge, edge
			band = false
		} else if band {
			fill = ooxml.Tint(t.accent, .8)
		}
		if t.variant == 2 {
			b = border{edge, edge, edge, edge}
		}
	case "Medium":
		if head {
			fill, text = t.accent, "FFFFFF"
		} else if band {
			fill = ooxml.Tint(t.accent, .8)
		}
		line := side{"thin", ooxml.Tint(t.accent, .4)}
		if t.variant == 0 {
			b[1], b[3] = line, line
		} else if t.variant == 1 && !head {
			b = border{side{"thin", "FFFFFF"}, side{"thin", "FFFFFF"}, side{"thin", "FFFFFF"}, side{"thin", "FFFFFF"}}
			if !band {
				fill = ooxml.Tint(t.accent, .8)
			}
			if band {
				fill = ooxml.Tint(t.accent, .6)
			}
			if foot || side1 {
				fill, text = t.accent, "FFFFFF"
			}
		}
	default: // Dark
		switch {
		case t.second != "": // Dark 8 to 11
			fill = ooxml.Tint(t.accent, .8)
			if band {
				fill = ooxml.Tint(t.accent, .6)
			}
			if head {
				fill, text = t.second, "FFFFFF"
			}
		default:
			base, darker := t.accent, ooxml.Tint(t.accent, -.25)
			if strings.Trim(t.accent, "0") == "" { // black cannot get darker
				base, darker = "737373", "404040"
			}
			fill, text = base, "FFFFFF"
			switch {
			case head:
				fill = "000000"
			case foot:
				fill = ooxml.Tint(base, -.5)
			case band || side1:
				fill = darker
			}
		}
	}
	line := side{}
	if t.kind != "Dark" {
		line = edge
	}
	if r == t.r0 || head {
		b[1] = line
	}
	if r == t.r1 || head {
		b[3] = line
	}
	if foot && (t.kind == "Medium" && (t.variant == 0 || t.variant == 2) || t.second != "") {
		b[1] = side{"double", t.accent}
		if t.variant == 2 {
			b[1].color = "000000"
		}
		if t.kind == "Medium" {
			fill, text = "", ""
		}
	}
	if t.kind != "Dark" && (t.variant != 2 && t.kind == "Light" || t.variant == 0) {
		b[0], b[2] = side{}, side{}
		if c == t.c0 && (t.variant > 0 || t.kind != "Light") {
			b[0] = edge
		}
		if c == t.c1 && (t.variant > 0 || t.kind != "Light") {
			b[2] = edge
		}
	}
	if l.fill == "" {
		l.fill = fill
	}
	if text != "" && (l.font.color == "" || l.font.color == "000000") {
		l.font.color = text
	}
	l.font.bold = l.font.bold || bold
	for i := range b {
		if l.border[i].style == "" {
			l.border[i] = b[i]
		}
	}
}
