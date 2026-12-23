package odsxlsx

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/odppptx"
)

// condRule is one rule of a conditional format: the condition and the look it
// puts on the cells that meet it.
type condRule struct {
	kind   string // cellIs, containsText, top10, duplicateValues, colorScale, dataBar
	op     string // Excel's operator
	text   string // for containsText
	vals   []string
	points []string // cfvo elements
	rank   int
	colors []string
	dxf    int
}

// condFmt is the conditional format of a range of cells.
type condFmt struct {
	rects []rect
	rules []condRule
}

// maxCondRules keeps the work of a hostile file small.
const maxCondRules = 200
const maxCondRects = 200

// readConds reads the conditional formats that a table lists.
func (b *book) readConds(s *sheet, tbl *el) {
	for _, cfs := range tbl.all("conditional-formats") {
		for _, cf := range cfs.all("conditional-format") {
			if len(s.conds) >= 200 {
				return
			}
			rects := b.ranges(cf.attr("target-range-address"))
			if len(rects) == 0 {
				continue
			}
			out := &condFmt{rects: rects}
			for _, k := range cf.kids {
				if rule, ok := b.condKid(k); ok {
					out.rules = append(out.rules, rule)
				}
			}
			if len(out.rules) > 0 {
				s.conds = append(s.conds, out)
			}
		}
	}
}

// ranges reads a cell range list such as Sheet.A1:Sheet.B3.
func (b *book) ranges(list string) (out []rect) {
	for _, tok := range rangeList(list) {
		a, z := odppptx.SplitRange(tok)
		r0, c0, ok1 := odppptx.CellRef(odppptx.AfterDot(a))
		r1, c1, ok2 := odppptx.CellRef(odppptx.AfterDot(z))
		if ok1 && ok2 && r1 >= r0 && c1 >= c0 {
			out = append(out, rect{r0, c0, r1, c1})
			if len(out) >= maxCondRects {
				return out
			}
		}
	}
	return out
}

// condKid turns one child of a conditional format into a rule.
func (b *book) condKid(k *el) (condRule, bool) {
	switch k.name {
	case "condition":
		return b.condExpr(k)
	case "color-scale":
		rule := condRule{kind: "colorScale"}
		for _, e := range k.all("color-scale-entry") {
			if c := colour(e.attr("color")); c != "" {
				rule.colors = append(rule.colors, c)
				rule.points = append(rule.points, cfvo(e))
			}
		}
		if len(rule.colors) < 2 {
			return rule, false
		}
		return rule, true
	case "data-bar":
		rule := condRule{kind: "dataBar"}
		for _, e := range k.all("formatting-entry") {
			rule.points = append(rule.points, cfvo(e))
		}
		if len(rule.points) != 2 {
			rule.points = []string{`<cfvo type="min"/>`, `<cfvo type="max"/>`}
		}
		if c := colour(k.attr("positive-color")); c != "" {
			rule.colors = append(rule.colors, c)
		}
		if len(rule.colors) == 0 {
			return rule, false
		}
		return rule, true
	}
	return condRule{}, false
}

// cfvo writes one point of a colour scale or of a data bar.
func cfvo(e *el) string {
	kind := e.attr("type")
	switch kind {
	case "minimum", "auto-minimum":
		return `<cfvo type="min"/>`
	case "maximum", "auto-maximum":
		return `<cfvo type="max"/>`
	case "number":
		kind = "num"
	case "percent", "percentile":
	default:
		return `<cfvo type="num" val="0"/>`
	}
	v, _ := num(e.attr("value"))
	return `<cfvo type="` + kind + `" val="` + number(v) + `"/>`
}

// condExpr reads a condition such as >20, top-elements(3) or duplicate.
func (b *book) condExpr(k *el) (condRule, bool) {
	look := *b.cellProps(k.attr("apply-style-name"))
	dxf := b.xf.dxfID(dxfRec{font: look.font, fill: look.fill})
	v := strings.TrimSpace(k.attr("value"))
	cond := condRule{kind: "cellIs", dxf: dxf}
	for _, c := range [...]struct{ odf, xl string }{
		{">=", "greaterThanOrEqual"}, {"<=", "lessThanOrEqual"}, {"<>", "notEqual"}, {"!=", "notEqual"},
		{">", "greaterThan"}, {"<", "lessThan"}, {"=", "equal"},
	} {
		if strings.HasPrefix(v, c.odf) {
			cond.op = c.xl
			cond.vals = []string{formula(v[len(c.odf):])}
			return cond, cond.vals[0] != ""
		}
	}
	switch {
	case strings.HasPrefix(v, "between("):
		inner := strings.TrimSuffix(strings.TrimPrefix(v, "between("), ")")
		a, z, ok := strings.Cut(inner, ",")
		if !ok {
			a, z, ok = strings.Cut(inner, ";")
		}
		if cond.op, cond.vals = "between", []string{formula(a), formula(z)}; !ok || cond.vals[0] == "" || cond.vals[1] == "" {
			return cond, false
		}
		return cond, true
	case strings.HasPrefix(v, "formula-is("):
		cond.kind, cond.vals = "expression", []string{formula(strings.TrimSuffix(strings.TrimPrefix(v, "formula-is("), ")"))}
		return cond, cond.vals[0] != ""
	case strings.HasPrefix(v, "top-elements("):
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(v, "top-elements("), ")"))
		cond.kind, cond.rank = "top10", max(1, min(n, 1000))
		return cond, true
	case v == "duplicate":
		cond.kind = "duplicateValues"
		return cond, true
	case strings.HasPrefix(v, "contains-text("):
		t := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(v, "contains-text("), ")"), `"'`)
		cond.kind, cond.op, cond.text = "containsText", "containsText", t
		return cond, t != ""
	}
	return cond, false
}

// styleRules gives the conditional formats that a cell style maps, through its
// parents.
func (b *book) styleRules(name string) []condRule {
	if rs, ok := b.condCache[name]; ok {
		return rs
	}
	rs := []condRule{}
	b.condCache[name] = rs // a map that leads back here finds nothing yet
	for _, st := range b.chain("table-cell", name) {
		for _, m := range st.all("map") {
			op, vals, kind, ok := mapRule(m.attr("condition"))
			if !ok {
				continue
			}
			look := *b.cellProps(m.attr("apply-style-name"))
			rs = append(rs, condRule{kind: kind, op: op, vals: vals,
				dxf: b.xf.dxfID(dxfRec{font: look.font, fill: look.fill})})
			if len(rs) >= maxCondRules {
				break
			}
		}
	}
	b.condCache[name] = rs
	return rs
}

// mapRule turns an ODF style:map condition into a rule. Conditions that need a
// formula that is not simple are left out.
func mapRule(cond string) (op string, vals []string, kind string, ok bool) {
	cond = strings.TrimSpace(cond)
	for _, c := range [...]struct{ call, op string }{
		{"cell-content-is-between(", "between"},
		{"cell-content-is-not-between(", "notBetween"},
	} {
		if !strings.HasPrefix(cond, c.call) {
			continue
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(cond, c.call), ")")
		a, z, have := strings.Cut(inner, ",")
		if !have || !isNumber(a) || !isNumber(z) {
			return "", nil, "", false
		}
		return c.op, []string{strings.TrimSpace(a), strings.TrimSpace(z)}, "cellIs", true
	}
	if strings.HasPrefix(cond, "cell-content()") {
		rest := strings.TrimSpace(strings.TrimPrefix(cond, "cell-content()"))
		for _, c := range [...]struct{ odf, xl string }{
			{"==", "equal"}, {"!=", "notEqual"}, {"<=", "lessThanOrEqual"},
			{">=", "greaterThanOrEqual"}, {"=", "equal"}, {"<", "lessThan"}, {">", "greaterThan"},
		} {
			if !strings.HasPrefix(rest, c.odf) {
				continue
			}
			v := strings.TrimSpace(rest[len(c.odf):])
			if !isNumber(v) {
				return "", nil, "", false
			}
			return c.xl, []string{v}, "cellIs", true
		}
	}
	return "", nil, "", false
}

// formula turns an expression of OpenDocument into one of Excel: [.A1] is A1
// there, and a semicolon a comma.
// shortcut: cells of other sheets are not known; then the rule is left out.
func formula(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "of:=")
	var out strings.Builder
	quoted := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
			out.WriteByte(c)
		case quoted:
			out.WriteByte(c)
		case c == ';':
			out.WriteByte(',')
		case c == '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 || s[i+1] != '.' {
				return ""
			}
			out.WriteString(strings.ReplaceAll(s[i+2:i+end], ":.", ":"))
			i += end
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

func isNumber(s string) bool {
	_, ok := num(strings.TrimSpace(s))
	return ok
}

// condsXML writes the conditional formats of a sheet: those the table lists, and
// those that the cells' styles map.
func (b *book) condsXML(w *strings.Builder, s *sheet) {
	written := 0
	for _, cf := range s.conds {
		if written >= maxCondRules {
			return
		}
		written += b.condXML(w, cf.rects, cf.rules, written)
	}
	by := map[string]map[int][]int{}
	rules := map[string][]condRule{}
	for r, row := range s.cells {
		for c, cd := range row {
			rs, ok := rules[cd.style]
			if !ok {
				rs = b.styleRules(cd.style)
				rules[cd.style] = rs
			}
			if len(rs) == 0 {
				continue
			}
			if by[cd.style] == nil {
				by[cd.style] = map[int][]int{}
			}
			by[cd.style][r] = append(by[cd.style][r], c)
		}
	}
	names := make([]string, 0, len(by))
	for name := range by {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rows := make([]int, 0, len(by[name]))
		for r := range by[name] {
			rows = append(rows, r)
		}
		sort.Ints(rows)
		for _, r := range rows {
			cols := by[name][r]
			sort.Ints(cols)
			for i := 0; i < len(cols); {
				j := i
				for j+1 < len(cols) && cols[j+1] == cols[j]+1 {
					j++
				}
				at := rect{r, cols[i], r, cols[j]}
				written += b.condXML(w, []rect{at}, rules[name], written)
				if written >= maxCondRules {
					return
				}
				i = j + 1
			}
		}
	}
}

// condXML writes one conditional format over some ranges, and gives how many
// rules it wrote.
func (b *book) condXML(w *strings.Builder, rects []rect, rules []condRule, priority int) int {
	if len(rects) == 0 || len(rules) == 0 {
		return 0
	}
	var refs []string
	for _, r := range rects {
		at := plainRef(r.r0, r.c0)
		if r.r1 != r.r0 || r.c1 != r.c0 {
			at += ":" + plainRef(r.r1, r.c1)
		}
		refs = append(refs, at)
	}
	sqref := strings.Join(refs, " ")
	fmt.Fprintf(w, `<conditionalFormatting sqref="%s">`, sqref)
	for i, rule := range rules {
		w.WriteString(ruleXML(rule, priority+i+1))
	}
	w.WriteString(`</conditionalFormatting>`)
	return len(rules)
}

// ruleXML writes one conditional format rule.
func ruleXML(r condRule, priority int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<cfRule type="%s"`, r.kind)
	if r.op != "" {
		fmt.Fprintf(&b, ` operator="%s"`, r.op)
	}
	if r.text != "" {
		fmt.Fprintf(&b, ` text="%s"`, esc(r.text))
	}
	if r.rank > 0 {
		fmt.Fprintf(&b, ` rank="%d"`, r.rank)
	}
	fmt.Fprintf(&b, ` dxfId="%d" priority="%d">`, r.dxf, priority)
	switch r.kind {
	case "colorScale":
		b.WriteString(`<colorScale>`)
		b.WriteString(strings.Join(r.points, ""))
		for _, c := range r.colors {
			fmt.Fprintf(&b, `<color rgb="FF%s"/>`, c)
		}
		b.WriteString(`</colorScale>`)
	case "dataBar":
		b.WriteString(`<dataBar>` + strings.Join(r.points, ""))
		for _, c := range r.colors {
			fmt.Fprintf(&b, `<color rgb="FF%s"/>`, c)
		}
		b.WriteString(`</dataBar>`)
	}
	for _, v := range r.vals {
		fmt.Fprintf(&b, `<formula>%s</formula>`, esc(v))
	}
	b.WriteString(`</cfRule>`)
	return b.String()
}
