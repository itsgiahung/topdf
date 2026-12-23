package msxls

import (
	"fmt"
	"math"
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// The conditional formats of a sheet, [MS-XLS] 2.4.42 to 2.4.44 and 2.4.56:
// a CONDFMT record names the cells, the CF records after it are its rules.
// Excel 2007 added CONDFMT12 and CF12 for colour scales, bars and icons.

// maxRules is what the reader of the .xlsx takes of one sheet.
const maxRules = 500

type conds struct {
	groups []*condGroup
	left   int            // rules still to come for the last group
	rules  int            // of the whole sheet
	seen   map[string]int // cells and test of a rule, so that CF12 does not repeat CF
	byID   map[[2]int]*condRule
}

type condGroup struct {
	sqref    string
	row, col int // the cell from which relative references count
	id       int
	read     int // CF records seen
	rules    []*condRule
}

type condRule struct {
	attrs, body string
	priority    int
	stop        bool
}

var (
	condOperators = [9]string{"", "between", "notBetween", "equal", "notEqual", "greaterThan", "lessThan", "greaterThanOrEqual", "lessThanOrEqual"}
	iconSets      = [17]string{"3Arrows", "3ArrowsGray", "3Flags", "3TrafficLights1", "3TrafficLights2",
		"3Signs", "3Symbols", "3Symbols2", "4Arrows", "4ArrowsGray", "4RedToBlack", "4Rating",
		"4TrafficLights", "5Arrows", "5ArrowsGray", "5Rating", "5Quarters"}
	cfvoTypes = map[int]string{1: "num", 2: "min", 3: "max", 4: "percent", 5: "percentile", 7: "formula"}
)

func (s *sheet) readCondFmt(r record) {
	s.conds.left = 0
	d := r.body
	if r.kind == recCondFmt12 {
		d = cfb.Cut(d, 12, len(d)-12)
	}
	if s.book.biff < 80 || len(d) < 14 {
		return
	}
	g := &condGroup{id: cfb.U16(d, 2) >> 1}
	var refs []string
	for i := range min(cfb.U16(d, 12), (len(d)-14)/8, 1024) {
		at := 14 + i*8
		r1, r2, c1, c2 := cfb.U16(d, at), cfb.U16(d, at+2), cfb.U16(d, at+4), cfb.U16(d, at+6)
		if r1 > r2 || c1 > c2 || c2 > 255 {
			continue
		}
		if len(refs) == 0 {
			g.row, g.col = r1, c1
		}
		refs = append(refs, ref(r1, c1)+":"+ref(r2, c2))
	}
	if len(refs) == 0 || len(s.conds.groups) == maxRules {
		return
	}
	g.sqref = strings.Join(refs, " ")
	s.book.spend(len(g.sqref))
	s.conds.groups = append(s.conds.groups, g)
	s.conds.left = cfb.U16(d, 0)
}

// readCF reads a CF or a CF12 record. A rule it cannot write is left out.
func (s *sheet) readCF(r record) {
	c := &s.conds
	if c.left <= 0 || c.rules >= maxRules {
		return
	}
	c.left--
	g := c.groups[len(c.groups)-1]
	icf := g.read
	g.read++

	b, d := s.book, r.body
	newer := r.kind == recCF12
	at := 0
	if newer {
		at = 12
	}
	if len(d) < at+6 {
		return
	}
	ct, cp := cfb.U8(d, at), cfb.U8(d, at+1)
	n1, n2 := cfb.U16(d, at+2), cfb.U16(d, at+4)
	at += 6
	var dxf []byte
	if newer {
		size := cfb.U32(d, at)
		at += 4
		if size == 0 {
			at += 2
		} else if size < 0 || size > len(d)-at {
			return
		} else {
			dxf = d[at : at+size]
			at += size
		}
	} else {
		// The size of the DXFN is what the formulas do not take.
		size := len(d) - at - n1 - n2
		if size < 6 {
			return
		}
		dxf = d[at : at+size]
		at += size
	}
	if at+n1+n2 > len(d) {
		return
	}
	f1, f2 := d[at:at+n1], d[at+n1:at+n1+n2]
	at += n1 + n2

	rule := &condRule{priority: c.rules + 1, stop: !newer} // Excel 97 applied one rule only
	if newer {
		at += 2 + cfb.U16(d, at) // the formula of "active"
		rule.stop = cfb.U8(d, at)&2 != 0
		if p := cfb.U16(d, at+1); p > 0 {
			rule.priority = p
		}
		at += 1 + 2 + 2 + 1 + 16
		if at > len(d) {
			return
		}
	}

	formulas := ""
	add := func(t []byte) bool {
		text, ok := b.formula(t, g.row, g.col)
		formulas += "<formula>" + escape(text) + "</formula>"
		return ok
	}
	key := ""
	switch ct {
	case 1:
		if cp < 1 || cp >= len(condOperators) || !add(f1) || cp <= 2 && !add(f2) {
			return
		}
		rule.attrs = `type="cellIs" operator="` + condOperators[cp] + `"`
		rule.body, key = formulas, rule.attrs+formulas
	case 2:
		if !add(f1) {
			return
		}
		rule.attrs, rule.body = `type="expression"`, formulas
		key = rule.attrs + formulas
	case 3, 4, 6:
		if !newer {
			return
		}
		var ok bool
		if rule.attrs, rule.body, ok = b.graded(ct, d[at:], g); !ok {
			return
		}
		key = rule.attrs + rule.body
	default:
		return
	}
	key = g.sqref + key
	if c.seen == nil {
		c.seen, c.byID = map[string]int{}, map[[2]int]*condRule{}
	}
	b.spend(len(key))
	if newer && c.seen[key] > 0 {
		return
	}
	c.seen[key]++
	if ct <= 2 {
		rule.attrs += ` dxfId="` + itoa(b.dxf(dxf)) + `"`
	}
	if !newer {
		c.byID[[2]int{g.id, icf}] = rule
	}
	g.rules = append(g.rules, rule)
	c.rules++
}

// readCFEx gives a CF rule the priority Excel 2007 keeps for it.
func (s *sheet) readCFEx(d []byte) {
	if len(d) < 25 || cfb.U32(d, 12) != 0 {
		return
	}
	if rule := s.conds.byID[[2]int{cfb.U16(d, 16), cfb.U16(d, 18)}]; rule != nil {
		if p := cfb.U16(d, 22); p > 0 {
			rule.priority = p
		}
		rule.stop = cfb.U8(d, 24)&2 != 0
	}
}

// graded reads what follows the header of a CF12 rule that is a colour scale,
// a data bar or an icon set.
func (b *book) graded(ct int, d []byte, g *condGroup) (attrs, body string, ok bool) {
	at := 0
	// cfvo reads one threshold and gives its attributes.
	cfvo := func() (string, bool) {
		kind, known := cfvoTypes[cfb.U8(d, at)]
		n := cfb.U16(d, at+1)
		at += 3
		if !known || at+n > len(d) {
			return "", false
		}
		t := d[at : at+n]
		at += n
		out := `<cfvo type="` + kind + `"`
		switch {
		case n > 0:
			text, ok := b.formula(t, g.row, g.col)
			if !ok {
				return "", false
			}
			out += ` val="` + escape(text) + `"`
		case kind != "min" && kind != "max":
			v := f64(d, at)
			if at += 8; math.IsNaN(v) || math.IsInf(v, 0) || at > len(d) {
				return "", false
			}
			out += ` val="` + value(v) + `"`
		}
		return out, true
	}
	colour := func() string {
		out := ""
		switch cfb.U32(d, at) {
		case 1:
			out = b.colour(cfb.U32(d, at+4))
		case 2:
			if at+8 <= len(d) {
				out = fmt.Sprintf("FF%02X%02X%02X", d[at+4], d[at+5], d[at+6])
			}
		} // shortcut: a theme colour drops the rule; read the Theme record if one turns up
		at += 16
		if out == "" {
			return ""
		}
		return `<color rgb="` + out + `"/>`
	}
	switch ct {
	case 3:
		points, colours := cfb.U8(d, 3), cfb.U8(d, 4)
		if points < 2 || points > 3 || colours != points {
			return
		}
		at = 6
		var stops, shades string
		for range points {
			v, known := cfvo()
			if !known {
				return
			}
			at += 8 // where the point stands on the scale
			stops += v + "/>"
		}
		for range colours {
			at += 8
			c := colour()
			if c == "" {
				return
			}
			shades += c
		}
		return `type="colorScale"`, "<colorScale>" + stops + shades + "</colorScale>", true
	case 4:
		at = 6
		c := colour()
		low, ok1 := cfvo()
		high, ok2 := cfvo()
		if c == "" || !ok1 || !ok2 {
			return
		}
		return `type="dataBar"`, "<dataBar>" + low + "/>" + high + "/>" + c + "</dataBar>", true
	}
	states, set, flags := cfb.U8(d, 3), cfb.U8(d, 4), cfb.U8(d, 5)
	if states < 3 || states > 5 || set >= len(iconSets) {
		return
	}
	at = 6
	body = `<iconSet iconSet="` + iconSets[set] + `"`
	if flags&1 != 0 {
		body += ` showValue="0"`
	}
	if flags&4 != 0 {
		body += ` reverse="1"`
	}
	body += ">"
	for range states {
		v, known := cfvo()
		if !known {
			return "", "", false
		}
		if cfb.U8(d, at) == 0 {
			v += ` gte="0"`
		}
		at += 5
		body += v + "/>"
	}
	return `type="iconSet"`, body + "</iconSet>", true
}

// dxf gives the number of what a DXFN changes, [MS-XLS] 2.5.90. A bit of its
// first four bytes set to 1 says that a property stays as it is.
func (b *book) dxf(d []byte) int {
	flags := cfb.U32(d, 0)
	at := 6
	var num, font, fill, border string
	if flags&(1<<25) != 0 { // number format
		if cfb.U16(d, 4)&1 != 0 { // written out
			size := cfb.U16(d, at)
			code, _ := b.text(d, at+2, 2)
			if code != "" {
				num = `<numFmt numFmtId="` + itoa(164+len(b.xfs)+len(b.dxfs)) + `" formatCode="` + escape(code) + `"/>`
			}
			at += max(size, 2)
		} else {
			if code := b.formats[cfb.U8(d, at+1)]; code != "" && flags&(1<<19) == 0 {
				num = `<numFmt numFmtId="` + itoa(cfb.U8(d, at+1)) + `" formatCode="` + escape(code) + `"/>`
			}
			at += 2
		}
	}
	if flags&(1<<26) != 0 { // font
		if f := cfb.Cut(d, at, 118); len(f) == 118 {
			style, keep := cfb.U32(f, 68), cfb.U32(f, 88)
			on := func(tag string, set bool) {
				if set {
					font += "<" + tag + "/>"
				} else {
					font += "<" + tag + ` val="0"/>`
				}
			}
			if keep&2 == 0 {
				if weight := cfb.U16(f, 72); weight < 0x7FFF {
					on("b", weight >= 700)
				}
				on("i", style&2 != 0)
			}
			if keep&0x80 == 0 {
				on("strike", style&0x80 != 0)
			}
			if c := b.colour(cfb.U32(f, 80) & 0xFFFF); c != "" && cfb.U32(f, 80) <= 0x7FFF {
				font += `<color rgb="` + c + `"/>`
			}
			if u, ok := underlines[cfb.U8(f, 76)]; ok && cfb.U32(f, 96)&1 == 0 {
				font += `<u val="` + u + `"/>`
			}
		}
		at += 118
	}
	if flags&(1<<27) != 0 { // alignment, which a rule of Excel cannot set
		at += 8
	}
	if flags&(1<<28) != 0 {
		styles, colours := cfb.U32(d, at), cfb.U32(d, at+4)
		for i, c := range [4]int{styles >> 16, styles >> 23, colours, colours >> 7} {
			style := styles >> (4 * i) & 0xF
			if flags&(1<<(10+i)) != 0 {
				style = 0
			}
			border += b.side(i, style, c&0x7F)
		}
		at += 8
	}
	if flags&(1<<29) != 0 {
		pattern, colours := cfb.U16(d, at)>>10, cfb.U16(d, at+2)
		hasPattern, hasFore, hasBack := flags&(1<<16) == 0, flags&(1<<17) == 0, flags&(1<<18) == 0
		fore, back := "", ""
		if hasFore {
			fore = b.colour(colours & 0x7F)
		}
		if hasBack {
			back = b.colour(colours >> 7 & 0x7F)
		}
		switch {
		case hasBack && (!hasPattern || pattern == 1): // the back is the colour that shows
			if back != "" {
				fill = `<patternFill patternType="solid"><bgColor rgb="` + back + `"/></patternFill>`
			}
		case hasPattern && pattern > 1 && pattern < len(fillPatterns):
			fill = `<patternFill patternType="` + fillPatterns[pattern] + `">`
			if fore != "" {
				fill += `<fgColor rgb="` + fore + `"/>`
			}
			if back != "" {
				fill += `<bgColor rgb="` + back + `"/>`
			}
			fill += `</patternFill>`
		}
	}
	out := "<dxf>"
	if font != "" {
		out += "<font>" + font + "</font>"
	}
	out += num
	if fill != "" {
		out += "<fill>" + fill + "</fill>"
	}
	if border != "" {
		out += "<border>" + border + "</border>"
	}
	out += "</dxf>"
	b.spend(len(out))
	if i, ok := b.dxfAt[out]; ok {
		return i
	}
	if b.dxfAt == nil {
		b.dxfAt = map[string]int{}
	}
	b.dxfAt[out] = len(b.dxfs)
	b.dxfs = append(b.dxfs, out)
	return len(b.dxfs) - 1
}

// xml writes the conditional formats of a sheet.
func (c *conds) xml() string {
	var w strings.Builder
	for _, g := range c.groups {
		if len(g.rules) == 0 {
			continue
		}
		w.WriteString(`<conditionalFormatting sqref="` + g.sqref + `">`)
		for _, r := range g.rules {
			w.WriteString(`<cfRule ` + r.attrs + ` priority="` + itoa(r.priority) + `"`)
			if r.stop {
				w.WriteString(` stopIfTrue="1"`)
			}
			w.WriteString(">" + r.body + "</cfRule>")
		}
		w.WriteString(`</conditionalFormatting>`)
	}
	return w.String()
}
