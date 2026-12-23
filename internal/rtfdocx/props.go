package rtfdocx

import (
	"strconv"
	"strings"
)

// chp is what makes a run look the way it does.
type chp struct {
	font    int    // index in the font table, -1 for the document's default
	size    int    // half-points, 0 for the document's default
	under   string // "" for none, else a w:u value
	ulColor string
	color   string // RRGGBB, "" for automatic
	shade   string // background, RRGGBB or ""
	vert    byte   // 0 none, 1 superscript, 2 subscript
	pos     int    // half-points raised
	spread  int    // twips between letters
	scale   int    // percent of width
	kerning int    // half-points
	rtl     bool   // the run is written from the right
	cfont   int    // the font and the size for such a run
	csize   int
	brd     border // around the letters
	cbold   bool
	bold    bool
	italic  bool
	strike  bool
	dstrike bool
	caps    bool
	small   bool
	hidden  bool
	outline bool
	shadow  bool
	emboss  bool
	imprint bool
}

// tab is one tab stop.
type tab struct {
	pos    int    // twips from the left margin
	kind   string // "", "center", "right", "decimal", "bar"
	leader string // "", "dot", "hyphen", "underscore", "heavy"
}

// border is one edge of a paragraph or a cell.
type border struct {
	kind  string // a w:val, "" for none
	w     int    // eighths of a point
	color string
	space int // twips
}

// pap is what makes a paragraph look the way it does.
type pap struct {
	align    string // "", "center", "right", "both", "distribute"
	li, ri   int    // twips
	fi       int
	sb, sa   int
	sl       int // twips, or 240ths of a line when slMult is 1
	slMult   bool
	keep     bool
	keepNext bool
	pageBrk  bool
	widow    byte // 1 on, 2 off, 0 as the document says
	rtl      bool
	context  bool // no space between paragraphs of one kind
	tabs     []tab
	brd      [4]border // top, left, bottom, right
	shade    string
	inTable  bool
	itap     int
	outline  int // outline level, -1 for none
	dropKind int // of a drop cap: 1 in the text, 2 in the margin
	dropSize int // its height in lines
}

// sec is the shape of a page.
type sec struct {
	paperW, paperH             int
	margL, margR, margT, margB int
	headerY, footerY           int
	gutter                     int
	landscape                  bool
	titlePage                  bool
	cols, colsSpace            int
	kind                       string // how it starts: "" for on a new page
	first                      int    // number of its first page, 0 to go on counting
}

// state is everything a group may change and put back.
type state struct {
	chp chp
	pap pap
	uc  int // characters to drop after \u
}

func newState() state {
	return state{chp: plain, pap: pap{outline: -1}, uc: 1}
}

var plain = chp{font: -1, cfont: -1}

// newSec is the page a document gets when it does not say.
func newSec() sec {
	return sec{paperW: 12240, paperH: 15840, margL: 1440, margR: 1440, margT: 1440, margB: 1440, headerY: 720, footerY: 720, cols: 1, colsSpace: 720}
}

var underline = map[string]string{
	"ul": "single", "uld": "dotted", "uldash": "dash", "uldashd": "dotDash",
	"uldashdd": "dotDotDash", "uldb": "double", "ulth": "thick", "ulwave": "wave",
	"ulhwave": "wavyHeavy", "ululdbwave": "wavyDouble", "ulw": "words",
	"ulthd": "dottedHeavy", "ulthdash": "dashedHeavy", "ulthdashd": "dashDotHeavy",
	"ulthdashdd": "dashDotDotHeavy", "ulthldash": "dashLongHeavy", "ulldash": "dashLong",
}

var borderKind = map[string]string{
	"brdrs": "single", "brdrdb": "double", "brdrdot": "dotted", "brdrdash": "dashed",
	"brdrhair": "single", "brdrsd": "double", "brdrth": "thick", "brdrnone": "nil",
	"brdrdashsm": "dashed", "brdrinset": "inset", "brdroutset": "outset", "brdrtriple": "triple",
	"brdrwavy": "wave", "brdrwavydb": "doubleWave", "brdrdashd": "dashDot", "brdrdashdd": "dashDotDot",
}

// prop applies a control word to the current state. It says false for words that
// make text or groups instead, which the caller handles.
func (c *conv) prop(t token) bool {
	st := &c.st
	ch := &st.chp
	switch t.name {
	// groups and paragraphs
	case "pard":
		st.pap = pap{outline: -1}
	case "plain":
		st.chp = plain

	// letters
	case "rtlch":
		ch.rtl = true
	case "ltrch":
		ch.rtl = false
	case "af":
		if ch.rtl {
			ch.cfont = max(0, min(4095, t.n))
		}
	case "afs":
		if ch.rtl {
			ch.csize = max(0, min(3276, t.n))
		}
	case "ab":
		if ch.rtl {
			ch.cbold = on(t)
		}
	case "ansicpg":
		c.ansicpg = max(0, min(65535, t.n))
	case "deff":
		c.defFont = max(0, min(4095, t.n))
	case "uc":
		st.uc = max(0, min(16, t.n))
	case "f":
		ch.font = max(0, min(4095, t.n))
	case "fs":
		ch.size = max(0, min(3276, t.n))
	case "b":
		ch.bold = on(t)
	case "i":
		ch.italic = on(t)
	case "strike":
		ch.strike = on(t)
	case "striked":
		ch.dstrike = on(t)
	case "caps":
		ch.caps = on(t)
	case "scaps":
		ch.small = on(t)
	case "v":
		ch.hidden = on(t)
	case "outl":
		ch.outline = on(t)
	case "shad":
		ch.shadow = on(t)
	case "embo":
		ch.emboss = on(t)
	case "impr":
		ch.imprint = on(t)
	case "super":
		ch.vert, ch.pos = 1, 0
	case "sub":
		ch.vert, ch.pos = 2, 0
	case "nosupersub":
		ch.vert, ch.pos = 0, 0
	case "up":
		ch.vert, ch.pos = 0, max(0, min(1000, t.n))
	case "dn":
		ch.vert, ch.pos = 0, -max(0, min(1000, t.n))
	case "cf":
		ch.color = c.colorAt(t.n)
	case "chcbpat", "cb":
		ch.shade = c.colorAt(t.n)
	case "highlight":
		ch.shade = c.colorAt(t.n)
	case "expndtw":
		ch.spread = max(-1000, min(1000, t.n))
	case "expnd":
		ch.spread = max(-1000, min(1000, t.n*5))
	case "charscalex":
		if t.n > 0 {
			ch.scale = max(1, min(600, t.n))
		}
	case "kerning":
		ch.kerning = max(0, min(200, t.n))
	case "ulc":
		ch.ulColor = c.colorAt(t.n)
	case "cs":
		if ch, ok := c.cstyles[t.n]; ok {
			st.chp = ch
		}
	case "s":
		if sty, ok := c.styles[t.n]; ok && !sty.cs {
			keep := st.pap.inTable
			itap := st.pap.itap
			st.pap = sty.pap
			st.pap.inTable, st.pap.itap = keep, itap
			st.chp = sty.chp
		}
	case "ulnone", "ul0":
		ch.under = ""
	default:
		if u, ok := underline[t.name]; ok {
			ch.under = u
			return true
		}
		return c.papWord(t)
	}
	return true
}

// papWord applies the paragraph, table-cell and section words.
func (c *conv) papWord(t token) bool {
	st := &c.st
	pa := &st.pap
	switch t.name {
	case "ql":
		pa.align = ""
	case "qc":
		pa.align = "center"
	case "qr":
		pa.align = "right"
	case "qj":
		pa.align = "both"
	case "qd":
		pa.align = "distribute"
	case "li", "lin":
		pa.li = max(-31680, min(31680, t.n))
	case "ri", "rin":
		pa.ri = max(-31680, min(31680, t.n))
	case "fi", "fin":
		pa.fi = max(-31680, min(31680, t.n))
	case "sb":
		pa.sb = max(-31680, min(31680, t.n))
	case "sa":
		pa.sa = max(-31680, min(31680, t.n))
	case "sl":
		pa.sl = max(-31680, min(31680, t.n))
	case "slmult":
		pa.slMult = t.n != 0
	case "keepn":
		pa.keepNext = on(t)
	case "keep":
		pa.keep = on(t)
	case "pagebb":
		pa.pageBrk = on(t)
	case "nowidctlpar":
		pa.widow = 2
	case "widctlpar":
		pa.widow = 1
	case "widowctrl":
		c.widow = true
	case "rtlpar":
		pa.rtl = true
	case "ltrpar":
		pa.rtl = false
	case "contextualspace":
		pa.context = on(t)
	case "sbauto":
		if on(t) {
			pa.sb = 280 // as a browser does
		}
	case "saauto":
		if on(t) {
			pa.sa = 280
		}
	case "intbl":
		pa.inTable = true
	case "itap":
		pa.itap = max(0, min(16, t.n))
	case "outlinelevel":
		pa.outline = max(0, min(9, t.n))

	// tabs
	case "tx":
		if len(pa.tabs) < 64 {
			pa.tabs = append(pa.tabs[:len(pa.tabs):len(pa.tabs)], tab{pos: max(0, min(31680, t.n)), kind: c.tabKind, leader: c.tabLeader})
		}
		c.tabKind, c.tabLeader = "", ""
	case "tqdec":
		c.tabKind = "decimal"
	case "tqc":
		c.tabKind = "center"
	case "tqr":
		c.tabKind = "right"
	case "tqb":
		c.tabKind = "bar"
	case "tql", "tqx":
		c.tabKind = ""
	case "tldot":
		c.tabLeader = "dot"
	case "tlhyph":
		c.tabLeader = "hyphen"
	case "tlul":
		c.tabLeader = "underscore"
	case "tlth":
		c.tabLeader = "heavy"
	case "tleq", "tlnone":
		c.tabLeader = ""

	// borders of a paragraph or a table cell
	case "brdrt":
		c.side, c.sideCell = 1, false
	case "brdrl":
		c.side, c.sideCell = 2, false
	case "brdrb":
		c.side, c.sideCell = 3, false
	case "brdrr":
		c.side, c.sideCell = 4, false
	case "clbrdrt":
		c.side, c.sideCell = 1, true
	case "clbrdrl":
		c.side, c.sideCell = 2, true
	case "clbrdrb":
		c.side, c.sideCell = 3, true
	case "clbrdrr":
		c.side, c.sideCell = 4, true
	case "trbrdrt", "trbrdrl", "trbrdrb", "trbrdrr", "trbrdrh", "trbrdrv":
		c.side, c.sideCell = 5+strings.IndexByte("tlbrhv", t.name[6]), true
	case "box":
		c.side, c.sideCell = 11, false
	case "chbrdr":
		c.side = 12
	case "dropcapt":
		pa.dropKind = t.n
	case "dropcapli":
		pa.dropSize = max(1, min(10, t.n))
	case "brdrnone":
		c.setBorder(edgeKind, "nil")
	case "brdrs", "brdrdb", "brdrdot", "brdrdash", "brdrhair", "brdrsd", "brdrth",
		"brdrdashsm", "brdrinset", "brdroutset", "brdrtriple", "brdrwavy",
		"brdrwavydb", "brdrdashd", "brdrdashdd":
		c.setBorder(edgeKind, borderKind[t.name])
	case "brdrw":
		c.setBorder(edgeWidth, max(0, min(255, t.n)))
	case "brdrcf":
		c.setBorder(edgeColor, c.colorAt(t.n))
	case "brsp":
		c.setBorder(edgeSpace, max(0, min(31680, t.n)))

	// shading
	case "cbpat":
		pa.shade = c.colorAt(t.n)
	case "clcbpat":
		c.pendCell().shade = c.colorAt(t.n)

	// table cells
	case "clvertalt":
		c.pendCell().vAlign = "top"
	case "clvertalc":
		c.pendCell().vAlign = "center"
	case "clvertalb":
		c.pendCell().vAlign = "bottom"
	case "clmgf":
		c.pendCell().mergeH = 1
	case "clmrg":
		c.pendCell().mergeH = 2
	case "clvmgf":
		c.pendCell().mergeV = 1
	case "clvmrg":
		c.pendCell().mergeV = 2
	// The two are swapped in Word, and so in every other program.
	case "clpadt":
		c.pendCell().pad[0] = max(0, min(31680, t.n))
	case "clpadl":
		c.pendCell().pad[1] = max(0, min(31680, t.n))
	case "clpadr":
		c.pendCell().pad[2] = max(0, min(31680, t.n))
	case "clpadb":
		c.pendCell().pad[3] = max(0, min(31680, t.n))

	// table rows
	case "trleft":
		if c.row != nil {
			c.row.left = max(-31680, min(31680, t.n))
		}
	case "trgaph":
		if c.row != nil {
			c.row.pad[0], c.row.pad[2] = max(0, min(5000, t.n)), max(0, min(5000, t.n))
		}
	case "trpaddl", "trpaddt", "trpaddr", "trpaddb":
		if c.row != nil {
			c.row.pad[strings.IndexByte("ltrb", t.name[6])] = max(0, min(5000, t.n))
		}
	case "trkeep":
		if c.row != nil {
			c.row.keep = on(t)
		}
	case "trrh":
		if c.row != nil {
			c.row.height = max(-31680, min(31680, t.n))
			c.row.exact = t.n < 0
		}
	case "trhdr":
		if c.row != nil {
			c.row.header = on(t)
		}
	case "trql":
		c.setTableAlign("")
	case "trqc":
		c.setTableAlign("center")
	case "trqr":
		c.setTableAlign("right")

	// the page
	case "landscape", "lndscpsxn", "paperw", "paperh", "margl", "margr", "margt", "margb", "gutter", "pgwsxn", "pghsxn", "marglsxn", "margrsxn", "margtsxn", "margbsxn", "guttersxn":
		c.secv.page(t)
		if !strings.HasSuffix(t.name, "sxn") { // of the whole document
			c.docv.page(t)
		}
	case "sbknone":
		c.secv.kind = "continuous"
	case "sbkcol":
		c.secv.kind = "nextColumn"
	case "sbkeven":
		c.secv.kind = "evenPage"
	case "sbkodd":
		c.secv.kind = "oddPage"
	case "sbkpage":
		c.secv.kind = ""
	case "pgnstarts":
		c.secv.first = max(0, min(30000, t.n))
	case "pgnrestart":
		c.secv.first = max(1, c.secv.first)
	case "pgncont":
		c.secv.first = 0
	case "headery":
		c.secv.headerY = max(0, min(100000, t.n))
	case "footery":
		c.secv.footerY = max(0, min(100000, t.n))
	case "facingp":
		c.doc.EvenOdd = true
	case "titlepg":
		c.secv.titlePage = on(t)
	case "cols":
		c.secv.cols = max(1, min(40, t.n))
	case "colsx":
		c.secv.colsSpace = max(0, min(31680, t.n))
	default:
		return false
	}
	return true
}

// page sets the paper and the margins.
func (s *sec) page(t token) {
	n := max(-100000, min(100000, t.n))
	switch strings.TrimSuffix(t.name, "sxn") {
	case "landscape", "lndscp":
		s.landscape = on(t)
	case "paperw", "pgw":
		s.paperW = max(0, n)
	case "paperh", "pgh":
		s.paperH = max(0, n)
	case "margl":
		s.margL = n
	case "margr":
		s.margR = n
	case "margt":
		s.margT = n
	case "margb":
		s.margB = n
	case "gutter":
		s.gutter = max(0, n)
	}
}

func on(t token) bool { return !t.hasN || t.n != 0 }

// Which part of a border the next \brdrw and friends are setting.
const (
	edgeKind = iota
	edgeWidth
	edgeColor
	edgeSpace
)

// setBorder works on the paragraph or on the cell whose definition is being read.
func (c *conv) setBorder(what int, v any) {
	var set []*border
	switch {
	case c.side == 0, c.sideCell && c.row == nil:
		return
	case c.side == 11:
		for i := range c.st.pap.brd {
			set = append(set, &c.st.pap.brd[i])
		}
	case c.side == 12:
		set = append(set, &c.st.chp.brd)
	case c.side >= 5:
		set = append(set, &c.row.brd[c.side-5])
	case c.sideCell:
		set = append(set, &c.pendCell().brd[c.side-1])
	default:
		set = append(set, &c.st.pap.brd[c.side-1])
	}
	for _, b := range set {
		switch what {
		case edgeKind:
			b.kind = v.(string)
		case edgeWidth:
			b.w = v.(int)
		case edgeColor:
			b.color = v.(string)
		case edgeSpace:
			b.space = v.(int)
		}
	}
}

func (c *conv) setTableAlign(a string) {
	if c.row != nil {
		c.row.align = a
	}
}

// rPr writes the properties of a run.
func (c *conv) rPr(ch chp) string {
	var b strings.Builder
	b.WriteString("<w:rPr>")
	if ch.rtl { // the renderer has one look for a run, so give it the one that counts
		if ch.cfont >= 0 {
			ch.font = ch.cfont
		}
		if ch.csize > 0 {
			ch.size = ch.csize
		}
		ch.bold = ch.cbold
	}
	if f := c.fontAt(ch.font); f != nil && f.name != "" {
		name := escape(f.name)
		b.WriteString(`<w:rFonts w:ascii="` + name + `" w:hAnsi="` + name + `" w:cs="` + name + `" w:eastAsia="` + name + `"`)
		if f.charset == 128 || f.charset == 129 || f.charset == 130 || f.charset == 134 || f.charset == 136 {
			b.WriteString(` w:hint="eastAsia"`)
		}
		b.WriteString("/>")
	}
	if ch.bold {
		b.WriteString("<w:b/>")
	}
	if ch.italic {
		b.WriteString("<w:i/>")
	}
	if ch.caps {
		b.WriteString("<w:caps/>")
	}
	if ch.small {
		b.WriteString("<w:smallCaps/>")
	}
	if ch.strike {
		b.WriteString("<w:strike/>")
	}
	if ch.dstrike {
		b.WriteString("<w:dstrike/>")
	}
	if ch.outline {
		b.WriteString("<w:outline/>")
	}
	if ch.shadow {
		b.WriteString("<w:shadow/>")
	}
	if ch.emboss {
		b.WriteString("<w:emboss/>")
	}
	if ch.imprint {
		b.WriteString("<w:imprint/>")
	}
	if ch.hidden {
		b.WriteString("<w:vanish/>")
	}
	if ch.color != "" {
		b.WriteString(`<w:color w:val="` + ch.color + `"/>`)
	}
	if ch.spread != 0 {
		b.WriteString(`<w:spacing w:val="` + strconv.Itoa(ch.spread) + `"/>`)
	}
	if ch.scale != 0 {
		b.WriteString(`<w:w w:val="` + strconv.Itoa(ch.scale) + `"/>`)
	}
	if ch.kerning != 0 {
		b.WriteString(`<w:kern w:val="` + strconv.Itoa(ch.kerning) + `"/>`)
	}
	if ch.pos != 0 {
		b.WriteString(`<w:position w:val="` + strconv.Itoa(ch.pos) + `"/>`)
	}
	if n := c.size(ch.size); n != 0 {
		b.WriteString(`<w:sz w:val="` + strconv.Itoa(n) + `"/><w:szCs w:val="` + strconv.Itoa(n) + `"/>`)
	}
	if ch.under != "" {
		b.WriteString(`<w:u w:val="` + ch.under + `"`)
		if ch.ulColor != "" {
			b.WriteString(` w:color="` + ch.ulColor + `"`)
		}
		b.WriteString("/>")
	}
	if ch.brd.kind != "" {
		b.WriteString("<w:bdr" + ch.brd.attrs() + "/>")
	}
	if ch.shade != "" {
		b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + ch.shade + `"/>`)
	}
	if ch.vert != 0 {
		if ch.vert == 1 {
			b.WriteString(`<w:vertAlign w:val="superscript"/>`)
		} else {
			b.WriteString(`<w:vertAlign w:val="subscript"/>`)
		}
	}
	if ch.rtl {
		b.WriteString("<w:rtl/>")
	}
	b.WriteString("</w:rPr>")
	return b.String()
}

// pPr writes the properties of a paragraph.
func (c *conv) pPr(pa pap, mark string) string {
	var b strings.Builder
	b.WriteString("<w:pPr>")
	if pa.rtl {
		b.WriteString("<w:bidi/>")
		switch pa.align { // here the sides are those of the paper, there of the reading
		case "":
			pa.align = "right"
		case "right":
			pa.align = "left"
		}
	}
	if pa.context {
		b.WriteString("<w:contextualSpacing/>")
	}
	if pa.dropKind == 1 || pa.dropKind == 2 {
		kind := [...]string{"", "drop", "margin"}[pa.dropKind]
		b.WriteString(`<w:framePr w:dropCap="` + kind + `" w:lines="` + strconv.Itoa(max(1, pa.dropSize)) + `" w:wrap="around" w:vAnchor="text" w:hAnchor="` + [...]string{"", "text", "page"}[pa.dropKind] + `"/>`)
	}
	if pa.keepNext {
		b.WriteString("<w:keepNext/>")
	}
	if pa.keep {
		b.WriteString("<w:keepLines/>")
	}
	if pa.pageBrk {
		b.WriteString("<w:pageBreakBefore/>")
	}
	if pa.widow == 2 || pa.widow == 0 && !c.widow {
		b.WriteString(`<w:widowControl w:val="0"/>`)
	}
	if s := borders("pBdr", pa.brd); s != "" {
		b.WriteString(s)
	}
	if pa.shade != "" {
		b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + pa.shade + `"/>`)
	}
	if len(pa.tabs) > 0 {
		b.WriteString("<w:tabs>")
		for _, t := range pa.tabs {
			b.WriteString(`<w:tab w:val="` + orDefault(t.kind, "left") + `" w:pos="` + strconv.Itoa(t.pos) + `"`)
			if t.leader != "" {
				b.WriteString(` w:leader="` + t.leader + `"`)
			}
			b.WriteString("/>")
		}
		b.WriteString("</w:tabs>")
	}
	if pa.sl != 0 || pa.sb != 0 || pa.sa != 0 {
		b.WriteString("<w:spacing")
		if pa.sb != 0 {
			b.WriteString(` w:before="` + strconv.Itoa(pa.sb) + `"`)
		}
		if pa.sa != 0 {
			b.WriteString(` w:after="` + strconv.Itoa(pa.sa) + `"`)
		}
		switch {
		case pa.sl != 0 && pa.slMult:
			b.WriteString(` w:line="` + strconv.Itoa(max(0, pa.sl)) + `" w:lineRule="auto"`)
		case pa.sl < 0:
			b.WriteString(` w:line="` + strconv.Itoa(-pa.sl) + `" w:lineRule="exact"`)
		case pa.sl > 0:
			b.WriteString(` w:line="` + strconv.Itoa(pa.sl) + `" w:lineRule="atLeast"`)
		}
		b.WriteString("/>")
	}
	if pa.li != 0 || pa.ri != 0 || pa.fi != 0 {
		b.WriteString("<w:ind")
		if pa.li != 0 {
			b.WriteString(` w:left="` + strconv.Itoa(pa.li) + `"`)
		}
		if pa.ri != 0 {
			b.WriteString(` w:right="` + strconv.Itoa(pa.ri) + `"`)
		}
		if pa.fi > 0 {
			b.WriteString(` w:firstLine="` + strconv.Itoa(pa.fi) + `"`)
		}
		if pa.fi < 0 {
			b.WriteString(` w:hanging="` + strconv.Itoa(-pa.fi) + `"`)
		}
		b.WriteString("/>")
	}
	if pa.align != "" {
		b.WriteString(`<w:jc w:val="` + pa.align + `"/>`)
	}
	if pa.outline >= 0 && pa.outline < 9 {
		b.WriteString(`<w:outlineLvl w:val="` + strconv.Itoa(pa.outline) + `"/>`)
	}
	b.WriteString(mark)
	b.WriteString("</w:pPr>")
	return b.String()
}

// sectPr writes the shape of one page.
func (c *conv) sectPr(s sec, hdrs, ftrs []string) string {
	var b strings.Builder
	b.WriteString("<w:sectPr>")
	for _, h := range hdrs {
		kind, id := splitEdge(h)
		b.WriteString(`<w:headerReference w:type="` + kind + `" r:id="` + id + `"/>`)
	}
	for _, f := range ftrs {
		kind, id := splitEdge(f)
		b.WriteString(`<w:footerReference w:type="` + kind + `" r:id="` + id + `"/>`)
	}
	if s.titlePage {
		b.WriteString("<w:titlePg/>")
	}
	if s.kind != "" {
		b.WriteString(`<w:type w:val="` + s.kind + `"/>`)
	}
	if s.first > 0 {
		b.WriteString(`<w:pgNumType w:start="` + strconv.Itoa(s.first) + `"/>`)
	}
	w, h := s.paperW, s.paperH
	if s.landscape && w < h { // most programs write the paper as it lies
		w, h = h, w
	}
	b.WriteString(`<w:pgSz w:w="` + strconv.Itoa(w) + `" w:h="` + strconv.Itoa(h) + `"/><w:pgMar w:top="` +
		strconv.Itoa(s.margT) + `" w:right="` + strconv.Itoa(s.margR) + `" w:bottom="` +
		strconv.Itoa(s.margB) + `" w:left="` + strconv.Itoa(s.margL) + `" w:header="` +
		strconv.Itoa(s.headerY) + `" w:footer="` + strconv.Itoa(s.footerY) + `" w:gutter="` +
		strconv.Itoa(s.gutter) + `"/>`)
	if s.cols > 1 {
		b.WriteString(`<w:cols w:num="` + strconv.Itoa(s.cols) + `" w:space="` + strconv.Itoa(s.colsSpace) + `"/>`)
	} else {
		b.WriteString("<w:cols/>")
	}
	b.WriteString("</w:sectPr>")
	return b.String()
}

func splitEdge(e string) (string, string) {
	if i := strings.IndexByte(e, ':'); i >= 0 {
		return e[i+1:], e[:i]
	}
	return "default", e
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
