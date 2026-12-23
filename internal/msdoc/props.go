package msdoc

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// sprms calls each for every change in a list of formatting changes ("grpprl").
func sprms(list []byte, each func(op int, arg []byte)) {
	for len(list) >= 2 {
		op := cfb.U16(list, 0)
		list = list[2:]
		n := [8]int{1, 1, 2, 4, 2, 2, 0, 3}[op>>13]
		if op>>13 == 6 {
			switch {
			case op == 0xD608: // a table definition has a two-byte length
				n = cfb.U16(list, 0) + 1
			case op == 0xC615 && cfb.U8(list, 0) == 255:
				n = 2 + cfb.U8(list, 1)*4
				n += 1 + cfb.U8(list, n)*3
			default:
				n = 1 + cfb.U8(list, 0)
			}
		}
		arg := cfb.Cut(list, 0, n)
		if arg == nil {
			return
		}
		each(op, arg)
		list = list[n:]
	}
}

// char is the look of some text. on holds its yes-or-no properties by the name
// WordprocessingML gives them.
type char struct {
	on                       map[string]bool
	font, fontAsia, fontElse int
	size, raise, space       int
	underline, script, scale int
	border                   string
	color, back, mark        string
	special, object, data    bool
	picture                  int
	symbol                   string
}

var toggles = map[int]string{
	0x0835: "b", 0x0836: "i", 0x0837: "strike", 0x0838: "outline", 0x0839: "shadow",
	0x083A: "smallCaps", 0x083B: "caps", 0x083C: "vanish", 0x2A53: "dstrike",
}

var underlines = map[int]string{
	1: "single", 2: "words", 3: "double", 4: "dotted", 6: "thick", 7: "dash", 9: "dotDash",
	10: "dotDotDash", 11: "wave", 20: "dottedHeavy", 23: "dashedHeavy", 39: "dashLong", 43: "wavyDouble",
}

var palette = [17]string{"", "000000", "0000FF", "00FFFF", "00FF00", "FF00FF", "FF0000", "FFFF00", "FFFFFF",
	"000080", "008080", "008000", "800080", "800000", "808000", "808080", "C0C0C0"}

func ico(n int) string {
	if n < len(palette) {
		return palette[n]
	}
	return ""
}

var marks = [17]string{"", "black", "blue", "cyan", "green", "magenta", "red", "yellow", "white",
	"darkBlue", "darkCyan", "darkGreen", "darkMagenta", "darkRed", "darkYellow", "darkGray", "lightGray"}

// colorRef reads a colour, "" for automatic.
func colorRef(b []byte) string {
	if len(b) < 4 || b[3] != 0 {
		return ""
	}
	return fmt.Sprintf("%02X%02X%02X", b[0], b[1], b[2])
}

// shade reads a new (10 bytes) or an old (2 bytes) shading: the colour that a
// pattern over a background comes to.
func shade(b []byte) string {
	var front, back string
	var pattern int
	switch {
	case len(b) >= 10:
		front, back, pattern = colorRef(b), colorRef(b[4:]), cfb.U16(b, 8)
	case len(b) >= 2:
		v := cfb.U16(b, 0)
		front, back, pattern = ico(v&31), ico(v>>5&31), v>>10
	}
	percent := 0
	switch {
	case pattern == 1:
		percent = 100
	case pattern >= 2 && pattern <= 13:
		percent = [...]int{5, 10, 20, 25, 30, 40, 50, 60, 70, 75, 80, 90}[pattern-2]
	case pattern >= 35 && pattern <= 62:
		percent = (pattern - 34) * 5 / 2
	}
	if percent == 0 {
		return back
	}
	if front == "" {
		front = "000000"
	}
	if back == "" {
		back = "FFFFFF"
	}
	var f, g [3]int
	fmt.Sscanf(front, "%02X%02X%02X", &f[0], &f[1], &f[2])
	fmt.Sscanf(back, "%02X%02X%02X", &g[0], &g[1], &g[2])
	for i := range f {
		f[i] = (f[i]*percent + g[i]*(100-percent)) / 100
	}
	return fmt.Sprintf("%02X%02X%02X", f[0], f[1], f[2])
}

// apply changes c by a list; base is what "as in the style" refers to.
func (c char) apply(d *doc, list []byte, base char) char {
	c.on = maps.Clone(c.on)
	if c.on == nil {
		c.on = map[string]bool{}
	}
	if d.deep > 8 { // styles of a crafted file can name each other for ever
		return c
	}
	d.spend(64 + len(list))
	d.deep++
	defer func() { d.deep-- }()
	sprms(list, func(op int, arg []byte) {
		v := cfb.U8(arg, 0)
		if name := toggles[op]; name != "" {
			switch v {
			case 0x80:
				c.on[name] = base.on[name]
			case 0x81:
				c.on[name] = !base.on[name]
			default:
				c.on[name] = v != 0
			}
			return
		}
		switch op {
		case 0x4A30:
			if s := d.style(cfb.U16(arg, 0), 0); s.kind == 2 {
				c = c.apply(d, s.chars, base)
			}
		case 0x0800: // text deleted while changes were tracked
			if v != 0 {
				c.on["vanish"] = true
			}
		case 0x2A3E:
			c.underline = v
		case 0x4852:
			c.scale = cfb.U16(arg, 0)
		case 0x6865:
			c.border = border(arg)
		case 0xCA72:
			c.border = border(arg[min(1, len(arg)):])
		case 0x8840:
			c.space = cfb.I16(arg, 0)
		case 0x2A42:
			c.color = ico(v)
		case 0x6870:
			c.color = colorRef(arg)
		case 0x4A43:
			c.size = cfb.U16(arg, 0)
		case 0x4845:
			c.raise = cfb.I16(arg, 0)
		case 0x2A48:
			c.script = v
		case 0x4A4F:
			c.font = cfb.U16(arg, 0)
		case 0x4A50:
			c.fontAsia = cfb.U16(arg, 0)
		case 0x4A51:
			c.fontElse = cfb.U16(arg, 0)
		case 0x2A0C:
			c.mark = ""
			if v < len(marks) {
				c.mark = marks[v]
			}
		case 0x4866:
			c.back = shade(arg)
		case 0xCA71:
			c.back = shade(arg[1:])
		case 0x0855:
			c.special = v != 0
		case 0x0806:
			c.data = v != 0
		case 0x080A:
			c.object = v != 0
		case 0x6A03:
			c.picture, c.special = cfb.U32(arg, 0), true
		case 0x6A09:
			c.symbol = fmt.Sprintf(`<w:sym w:font="%s" w:char="%04X"/>`, escape(d.fontName(cfb.U16(arg, 0))), cfb.U16(arg, 2))
		}
	})
	return c
}

func (c char) xml(d *doc) string {
	var b strings.Builder
	b.WriteString("<w:rPr>")
	if ascii := d.fontName(c.font); ascii != "" {
		other := d.fontName(c.fontElse)
		if other == "" {
			other = ascii
		}
		fmt.Fprintf(&b, `<w:rFonts w:ascii="%s" w:hAnsi="%s" w:cs="%s"`, escape(ascii), escape(other), escape(other))
		if asia := d.fontName(c.fontAsia); asia != "" {
			fmt.Fprintf(&b, ` w:eastAsia="%s"`, escape(asia))
		}
		b.WriteString("/>")
	}
	for _, name := range slices.Sorted(maps.Keys(c.on)) {
		if c.on[name] {
			fmt.Fprintf(&b, "<w:%s/>", name)
		}
	}
	if c.color != "" {
		fmt.Fprintf(&b, `<w:color w:val="%s"/>`, c.color)
	}
	if c.scale > 0 && c.scale <= 600 && c.scale != 100 {
		fmt.Fprintf(&b, `<w:w w:val="%d"/>`, c.scale)
	}
	if c.space != 0 {
		fmt.Fprintf(&b, `<w:spacing w:val="%d"/>`, c.space)
	}
	if c.raise != 0 {
		fmt.Fprintf(&b, `<w:position w:val="%d"/>`, c.raise)
	}
	fmt.Fprintf(&b, `<w:sz w:val="%d"/>`, c.size)
	if c.mark != "" {
		fmt.Fprintf(&b, `<w:highlight w:val="%s"/>`, c.mark)
	}
	if c.underline != 0 {
		kind := underlines[c.underline]
		if kind == "" {
			kind = "single"
		}
		fmt.Fprintf(&b, `<w:u w:val="%s"/>`, kind)
	}
	if c.border != "" {
		fmt.Fprintf(&b, `<w:bdr %s/>`, c.border)
	}
	if c.back != "" {
		fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, c.back)
	}
	if c.script == 1 || c.script == 2 {
		fmt.Fprintf(&b, `<w:vertAlign w:val="%s"/>`, [...]string{"", "superscript", "subscript"}[c.script])
	}
	b.WriteString("</w:rPr>")
	return b.String()
}

// border is one line of a frame, in WordprocessingML; "" when not given.
func border(b []byte) string {
	var width, kind, space int
	color := "auto"
	switch {
	case len(b) >= 8:
		if c := colorRef(b); c != "" {
			color = c
		}
		width, kind, space = int(b[4]), int(b[5]), int(b[6]&31)
	case len(b) >= 4 && uint32(cfb.U32(b, 0)) != 0xFFFFFFFF:
		if c := ico(int(b[2])); c != "" {
			color = c
		}
		width, kind, space = int(b[0]), int(b[1]), int(b[3]&31)
	default:
		return ""
	}
	name := map[int]string{0: "nil", 255: "nil", 3: "double", 6: "dotted", 7: "dashed", 8: "dotDash", 9: "dotDotDash", 10: "triple"}[kind]
	if name == "" {
		name = "single"
	}
	return fmt.Sprintf(`w:val="%s" w:sz="%d" w:space="%d" w:color="%s"`, name, width, space, color)
}

var (
	boxSides   = []string{"top", "left", "bottom", "right"}
	tableSides = []string{"top", "left", "bottom", "right", "insideH", "insideV"}
)

func bordersXML(name string, sides []string, lines map[string]string) string {
	var b strings.Builder
	for _, side := range sides {
		if lines[side] != "" {
			fmt.Fprintf(&b, "<w:%s %s/>", side, lines[side])
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "<w:" + name + ">" + b.String() + "</w:" + name + ">"
}

// para is the look of a paragraph; for the mark that ends a table row, row
// keeps the changes that describe the row.
type para struct {
	style, align, level, list  int
	left, right, first         int
	before, after              int
	line                       int
	multiple                   bool
	autoBefore, autoAfter      bool
	keep, keepNext, breakFirst bool
	tight                      bool
	tabs                       map[int]int
	lines                      map[string]string
	back                       string
	inTable, rowEnd            bool
	cellEnd, innerRowEnd       bool
	depth                      int
	drop, dropGap              int // the kind of drop cap and its lines, and the text's distance
	row                        []byte
	frame                      place // of a paragraph that stands apart, such as a page number
	frameWidth                 int
}

// place is where a floating table stands, and how far text keeps off.
type place struct {
	code                     int // what x and y count from
	x, y                     int // as stored: one more than the distance, or a code
	left, top, right, bottom int
}

// xml gives the attributes of w:tblpPr that say where.
func (p place) xml() string {
	return p.attrs("vertAnchor", "horzAnchor", "tblpX", "tblpY", "tblpXSpec", "tblpYSpec")
}

// attrs says where, under the names of the element that asks: the two
// anchors, the two distances and the two alignments.
func (p place) attrs(names ...string) string {
	var b strings.Builder
	if v := p.code >> 4 & 3; v < 3 {
		fmt.Fprintf(&b, ` w:%s="%s"`, names[0], [...]string{"margin", "page", "text"}[v])
	}
	if h := p.code >> 6 & 3; h < 3 {
		fmt.Fprintf(&b, ` w:%s="%s"`, names[1], [...]string{"text", "margin", "page"}[h])
	}
	at := func(n, v int, codes map[int]string) {
		if align := codes[v]; align != "" {
			fmt.Fprintf(&b, ` w:%s="%s"`, names[n+2], align)
		} else {
			if v > 0 {
				v--
			}
			fmt.Fprintf(&b, ` w:%s="%d"`, names[n], v)
		}
	}
	at(2, p.x, map[int]string{-4: "center", -8: "right", -12: "inside", -16: "outside"})
	at(3, p.y, map[int]string{-4: "top", -8: "center", -12: "bottom", -16: "inside", -20: "outside"})
	return b.String()
}

func (p para) apply(d *doc, list []byte) para {
	p.tabs, p.lines = maps.Clone(p.tabs), maps.Clone(p.lines)
	if p.tabs == nil {
		p.tabs, p.lines = map[int]int{}, map[string]string{}
	}
	if d.deep > 8 {
		return p
	}
	d.spend(64 + len(list))
	d.deep++
	defer func() { d.deep-- }()
	sprms(list, func(op int, arg []byte) {
		v, on := cfb.I16(arg, 0), cfb.U8(arg, 0) != 0
		switch op {
		case 0x2403, 0x2461:
			p.align = cfb.U8(arg, 0)
		case 0x2405:
			p.keep = on
		case 0x2406:
			p.keepNext = on
		case 0x2407:
			p.breakFirst = on
		case 0x260A:
			p.level = cfb.U8(arg, 0)
		case 0x460B:
			if p.list != v {
				p.list = v
				if l := d.listLevel(v, p.level); l != nil {
					p.left, p.first = 0, 0 // a level says nothing of an indent of 0
					p = p.apply(d, l.paras)
				}
			}
		case 0x840E, 0x845D:
			p.right = v
		case 0x840F, 0x845E:
			p.left = v
		case 0x8411, 0x8460:
			p.first = v
		case 0x6412:
			p.line, p.multiple = v, cfb.U16(arg, 2) != 0
		case 0xA413:
			p.before = spacing(arg)
		case 0xA414:
			p.after = spacing(arg)
		case 0x245B:
			p.autoBefore = on
		case 0x245C:
			p.autoAfter = on
		case 0x842F:
			p.dropGap = v
		case 0x442C:
			p.drop = cfb.U16(arg, 0)
		case 0x246D:
			p.tight = on
		case 0x261B:
			p.frame.code = cfb.U8(arg, 0)
		case 0x8418:
			p.frame.x = v
		case 0x8419:
			p.frame.y = v
		case 0x841A:
			p.frameWidth = cfb.U16(arg, 0)
		case 0xC60D, 0xC615:
			at := 1
			n, width := cfb.U8(arg, at), 2
			if op == 0xC615 {
				width = 4
			}
			for i := range n {
				delete(p.tabs, cfb.I16(arg, at+1+i*2))
			}
			at += 1 + n*width
			n = cfb.U8(arg, at)
			for i := range n {
				p.tabs[cfb.I16(arg, at+1+i*2)] = cfb.U8(arg, at+1+n*2+i)
			}
		case 0x6424, 0x6425, 0x6426, 0x6427:
			p.lines[boxSides[op-0x6424]] = border(arg)
		case 0xC64E, 0xC64F, 0xC650, 0xC651:
			p.lines[boxSides[op-0xC64E]] = border(arg[1:])
		case 0x442D:
			p.back = shade(arg)
		case 0xC64D:
			p.back = shade(arg[1:])
		case 0x2416:
			p.inTable = on
		case 0x2417:
			p.rowEnd = on
		case 0x6649:
			p.depth = cfb.I32(arg, 0)
		case 0x244B:
			p.cellEnd = on
		case 0x244C:
			p.innerRowEnd = on
		case 0x6645, 0x6646: // more changes, too long to keep here
			at := cfb.U32(arg, 0)
			if more := cfb.Cut(d.data, at+2, cfb.U16(d.data, at)); more != nil {
				p = p.apply(d, more)
			}
		default:
			if op>>10&7 == 5 {
				p.row = append(append(slices.Clip(p.row), byte(op), byte(op>>8)), arg...)
			}
		}
	})
	return p
}

func (p para) xml(d *doc, mark string) string {
	var b strings.Builder
	b.WriteString("<w:pPr>")
	flag := func(on bool, name string) {
		if on {
			b.WriteString("<w:" + name + "/>")
		}
	}
	flag(p.keepNext, "keepNext")
	flag(p.keep, "keepLines")
	flag(p.breakFirst, "pageBreakBefore")
	if kind := p.drop & 7; (kind == 1 || kind == 2) && !p.inTable {
		fmt.Fprintf(&b, `<w:framePr w:dropCap="%s" w:lines="%d" w:hSpace="%d" w:wrap="around" w:vAnchor="text" w:hAnchor="%s"/>`,
			[...]string{"", "drop", "margin"}[kind], max(1, p.drop>>3&31), p.dropGap, [...]string{"", "text", "page"}[kind])
	}
	if (p.frame.x != 0 || p.frame.y != 0) && p.drop&7 == 0 && !p.inTable {
		b.WriteString(`<w:framePr w:wrap="around"`)
		if p.frameWidth > 0 {
			fmt.Fprintf(&b, ` w:w="%d"`, p.frameWidth)
		}
		b.WriteString(p.frame.attrs("vAnchor", "hAnchor", "x", "y", "xAlign", "yAlign") + "/>")
	}
	if p.list > 0 && p.list < 0x7FF {
		fmt.Fprintf(&b, `<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, min(p.level, 8), d.listNumber(p.list))
	}
	b.WriteString(bordersXML("pBdr", boxSides, p.lines))
	if p.back != "" {
		fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, p.back)
	}
	if len(p.tabs) > 0 {
		b.WriteString("<w:tabs>")
		for _, at := range slices.Sorted(maps.Keys(p.tabs)) {
			kind := [8]string{"left", "center", "right", "decimal", "bar", "left", "left", "left"}[p.tabs[at]&7]
			fill := [8]string{"none", "dot", "hyphen", "underscore", "heavy", "middleDot", "none", "none"}[p.tabs[at]>>3&7]
			fmt.Fprintf(&b, `<w:tab w:val="%s" w:leader="%s" w:pos="%d"/>`, kind, fill, at)
		}
		b.WriteString("</w:tabs>")
	}
	before, after := p.before, p.after
	auto := ""
	if p.autoBefore {
		before, auto = 280, ` w:beforeAutospacing="1"`
	}
	if p.autoAfter {
		after, auto = 280, auto+` w:afterAutospacing="1"`
	}
	// Said as automatic too, so that items of one list close up as in Word.
	fmt.Fprintf(&b, `<w:spacing w:before="%d" w:after="%d"%s`, before, after, auto)
	switch {
	case p.line == 0:
		b.WriteString(` w:line="240" w:lineRule="auto"/>`)
	case p.multiple:
		fmt.Fprintf(&b, ` w:line="%d" w:lineRule="auto"/>`, p.line)
	case p.line < 0:
		fmt.Fprintf(&b, ` w:line="%d" w:lineRule="exact"/>`, -p.line)
	default:
		fmt.Fprintf(&b, ` w:line="%d" w:lineRule="atLeast"/>`, p.line)
	}
	fmt.Fprintf(&b, `<w:ind w:left="%d" w:right="%d"`, p.left, p.right)
	if p.first < 0 {
		fmt.Fprintf(&b, ` w:hanging="%d"/>`, -p.first)
	} else {
		fmt.Fprintf(&b, ` w:firstLine="%d"/>`, p.first)
	}
	if p.align > 0 && p.align < 6 {
		fmt.Fprintf(&b, `<w:jc w:val="%s"/>`, [6]string{"left", "center", "right", "both", "distribute", "both"}[p.align])
	}
	b.WriteString(mark) // the look of the mark sets the height of an empty line
	b.WriteString("</w:pPr>")
	return b.String()
}

// cell and row describe a table row as Word stores it: every row has its own
// column edges.
type cell struct {
	flags      int
	lines      map[string]string
	back       string
	valign     int
	rowsMerged int
	pad        map[string]int
}

type row struct {
	edges         []int
	cells         []cell
	align, height int
	gap           int
	header, noCut bool
	floating      bool
	where         place
	lines         map[string]string
	pad           map[string]int
}

func readRow(list []byte) row {
	r := row{lines: map[string]string{}, pad: map[string]int{}}
	each := func(first, limit int, do func(*cell)) {
		for i := max(first, 0); i < min(limit, len(r.cells)); i++ {
			do(&r.cells[i])
		}
	}
	sprms(list, func(op int, arg []byte) {
		switch op {
		case 0x5400, 0x548A:
			r.align = cfb.U16(arg, 0)
		case 0x360D:
			r.floating, r.where.code = true, cfb.U8(arg, 0)
		case 0x940E:
			r.floating, r.where.x = true, cfb.I16(arg, 0)
		case 0x940F:
			r.floating, r.where.y = true, cfb.I16(arg, 0)
		case 0x9410:
			r.where.left = cfb.I16(arg, 0)
		case 0x9411:
			r.where.top = cfb.I16(arg, 0)
		case 0x941E:
			r.where.right = cfb.I16(arg, 0)
		case 0x941F:
			r.where.bottom = cfb.I16(arg, 0)
		case 0x9601:
			if len(r.edges) > 0 {
				move := cfb.I16(arg, 0) - (r.edges[0] + r.gap)
				for i := range r.edges {
					r.edges[i] += move
				}
			}
		case 0x9602:
			r.gap = cfb.I16(arg, 0)
		case 0x3403, 0x3466:
			r.noCut = arg[0] != 0
		case 0x3404:
			r.header = arg[0] != 0
		case 0x9407:
			r.height = cfb.I16(arg, 0)
		case 0xD605:
			for i, side := range tableSides {
				r.lines[side] = border(cfb.Cut(arg, 1+i*4, 4))
			}
		case 0xD613:
			for i, side := range tableSides {
				r.lines[side] = border(cfb.Cut(arg, 1+i*8, 8))
			}
		case 0xD608:
			n := min(cfb.U8(arg, 2), 63)
			r.edges, r.cells = nil, make([]cell, n)
			for i := range n + 1 {
				r.edges = append(r.edges, cfb.I16(arg, 3+i*2))
			}
			for i := range r.cells {
				tc := cfb.Cut(arg, 3+(n+1)*2+i*20, 20)
				if tc == nil {
					continue
				}
				c := &r.cells[i]
				c.flags, c.lines = cfb.U16(tc, 0), map[string]string{}
				c.valign, c.rowsMerged = c.flags>>7&3, c.flags>>5&3
				for j, side := range boxSides {
					if cfb.U32(tc, 4+j*4) != 0 {
						c.lines[side] = border(tc[4+j*4 : 8+j*4])
					}
				}
			}
		case 0xD609:
			for i := range (len(arg) - 1) / 2 {
				each(i, i+1, func(c *cell) { c.back = shade(arg[1+i*2 : 3+i*2]) })
			}
		case 0xD612, 0xD616, 0xD60C:
			first := map[int]int{0xD612: 0, 0xD616: 22, 0xD60C: 44}[op]
			for i := range (len(arg) - 1) / 10 {
				each(first+i, first+i+1, func(c *cell) { c.back = shade(arg[1+i*10 : 11+i*10]) })
			}
		case 0xD620, 0xD62F:
			line := border(arg[min(4, len(arg)):])
			each(cfb.U8(arg, 1), cfb.U8(arg, 2), func(c *cell) {
				for i, side := range boxSides {
					if cfb.U8(arg, 3)>>i&1 != 0 && c.lines != nil {
						c.lines[side] = line
					}
				}
			})
		case 0xD62B:
			each(cfb.U8(arg, 1), cfb.U8(arg, 1)+1, func(c *cell) { c.rowsMerged = cfb.U8(arg, 2) })
		case 0x7629:
			flow := cfb.U16(arg, 2) & 7
			each(cfb.U8(arg, 0), cfb.U8(arg, 1), func(c *cell) { c.flags = c.flags&^(7<<2) | flow<<2 })
		case 0xD62C:
			each(cfb.U8(arg, 1), cfb.U8(arg, 2), func(c *cell) { c.valign = cfb.U8(arg, 3) })
		case 0x5624:
			each(cfb.U8(arg, 0), cfb.U8(arg, 1), func(c *cell) { c.flags |= 2 })
			each(cfb.U8(arg, 0), cfb.U8(arg, 0)+1, func(c *cell) { c.flags = c.flags&^3 | 1 })
		case 0x7623:
			for i := cfb.U8(arg, 0); i < cfb.U8(arg, 1) && i+1 < len(r.edges); i++ {
				move := cfb.I16(arg, 2) - (r.edges[i+1] - r.edges[i])
				for j := i + 1; j < len(r.edges); j++ {
					r.edges[j] += move
				}
			}
		case 0xD632:
			each(cfb.U8(arg, 1), cfb.U8(arg, 2), func(c *cell) {
				for i, side := range boxSides {
					if cfb.U8(arg, 3)>>i&1 != 0 && cfb.U8(arg, 4) == 3 {
						if c.pad == nil {
							c.pad = map[string]int{}
						}
						c.pad[side] = cfb.U16(arg, 5)
					}
				}
			})
		case 0xD634:
			for i, side := range boxSides {
				if cfb.U8(arg, 3)>>i&1 != 0 && cfb.U8(arg, 4) == 3 {
					r.pad[side] = cfb.U16(arg, 5)
				}
			}
		}
	})
	return r
}

// spacing reads the space before or after a paragraph. Word allows 31680 twips
// at most; files that hold 0xFFFF there mean none.
func spacing(arg []byte) int {
	if v := cfb.U16(arg, 0); v <= 31680 {
		return int(v)
	}
	return 0
}
