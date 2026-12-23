// Package rtfdocx turns an RTF file into a .docx that our own renderer prints.
// Every property is written straight onto the run or the paragraph, because the
// only reader is ours.
package rtfdocx

import (
	"strings"
	"unicode/utf8"

	"github.com/itsgiahung/topdf/internal/ooxml"
	"golang.org/x/text/unicode/norm"
)

var escape = ooxml.Escape

type font struct {
	name    string
	charset int
}

// symbol tells whether the letters of the font are pictures. Some programs give
// that charset to ordinary fonts.
func (f *font) symbol() bool {
	return f.charset == 2 && (strings.Contains(f.name, "Symbol") || strings.Contains(f.name, "dings"))
}

type conv struct {
	d     *doc
	doc   *ooxml.Docx
	lo    int
	hi    int
	toks  *int // all the tokens this file has cost, shared with sub-readers
	wrote *int // bytes written so far, shared too

	stack []state
	st    state

	edges *int // headers and footers, shared too

	secv sec // section properties, which no group scopes
	docv sec // those of the document, which \sectd goes back to

	widow bool // \widowctrl

	ansicpg int
	defFont int

	fonts   []font
	colors  []string
	styles  map[int]style
	cstyles map[int]chp

	tabKind   string
	tabLeader string

	blocks []any
	para   *paraBlock

	levels []*level      // the open tables, the outermost first
	defs   [maxNest]*row // the last \trowd at each depth
	row    *row          // the one that is being read
	open   bool          // between \trowd and \row
	pend   *tcell

	side     int  // border edge being set, 1 top to 4 right
	sideCell bool // the cell under construction is the target

	picts     int
	pictBytes int

	hdrs, ftrs []string // "rId:type" of the section being read

	notes  int
	prefix []string

	high     rune   // high half of a pair from \u
	skipLeft int    // fallback characters still to drop
	raw      []byte // bytes not yet read as letters, so a two byte code page works
}

// paraBlock is one paragraph: what it looks like, and its runs as XML.
type paraBlock struct {
	pap   pap
	parts []string
	sect  string // sectPr for a section that ends here
	mark  chp    // the look of its end, which gives an empty one its height
	buf   strings.Builder
	chp   chp
	has   bool
}

// ToDocx converts. Damaged files give ooxml.ErrBroken, huge ones ErrTooBig.
func ToDocx(file []byte) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, ooxml.ErrBroken
		}
	}()
	d, err := tokenize(file)
	if err != nil {
		return nil, err
	}
	if len(d.tk) < 2 || d.tk[0].kind != tGroupOpen || d.tk[1].kind != tWord || d.tk[1].name != "rtf" {
		return nil, ooxml.ErrBroken
	}
	c := &conv{d: d, doc: &ooxml.Docx{}, st: newState(), toks: new(int), wrote: new(int), edges: new(int), secv: newSec(), docv: newSec()}
	c.hi = len(d.tk)
	if err := c.run(); err != nil {
		return nil, err
	}
	c.flushPara()
	c.finish()
	if *c.wrote > maxText {
		return nil, ooxml.ErrTooBig
	}
	return c.doc.Bytes(nil)
}

// child reads a token range with a state of its own: a header, a footnote, or
// the text of a list bullet.
func (c *conv) child(lo, hi int) *conv {
	sub := *c
	sub.stack = nil
	sub.st = newState()
	sub.blocks, sub.para = nil, nil
	sub.levels, sub.defs, sub.row, sub.pend, sub.open = nil, [maxNest]*row{}, nil, nil, false
	sub.hdrs, sub.ftrs = nil, nil
	sub.prefix, sub.high, sub.skipLeft, sub.raw = nil, 0, 0, nil
	sub.lo, sub.hi = lo, hi
	return &sub
}

func (c *conv) run() error {
	for i := c.lo; i < c.hi; {
		if *c.toks++; *c.toks > 2*maxTokens || *c.wrote > maxText {
			return ooxml.ErrTooBig
		}
		t := c.d.tk[i]
		switch t.kind {
		case tGroupOpen:
			c.flushRaw()
			c.skipLeft = 0
			end, err := c.group(i)
			if err != nil {
				return err
			}
			if end >= 0 {
				i = end + 1
				continue
			}
			c.stack = append(c.stack, c.st)
			i++
		case tGroupClose:
			c.flushRaw()
			c.skipLeft = 0
			if len(c.stack) > 0 {
				c.st = c.stack[len(c.stack)-1]
				c.stack = c.stack[:len(c.stack)-1]
			}
			i++
		case tWord:
			c.flushRaw()
			if !c.prop(t) {
				c.word(t)
			}
			i++
		case tSymbol:
			if t.name != "'" {
				c.flushRaw()
			}
			c.symbol(t)
			i++
		case tText:
			c.text(t.text)
			i++
		}
	}
	return nil
}

// group looks at a group and says where it ends, or -1 to read it as ordinary
// text with its own copy of the state.
func (c *conv) group(i int) (int, error) {
	end := c.d.match[i]
	j := i + 1
	star := false
	if j < end && c.d.tk[j].kind == tSymbol && c.d.tk[j].name == "*" {
		star = true
		j++
	}
	if j >= end || c.d.tk[j].kind != tWord {
		return -1, nil
	}
	name := c.d.tk[j].name
	if star && !starKeep[name] {
		return end, nil
	}
	switch name {
	case "fonttbl":
		c.fontTable(j+1, end)
		return end, nil
	case "colortbl":
		c.colorTable(j+1, end)
		return end, nil
	case "stylesheet":
		c.styleSheet(j+1, end)
		return end, nil
	case "pict":
		return end, c.picture(i)
	case "shp":
		return end, c.shape(i)
	case "footnote":
		return end, c.footnote(i)
	case "header", "headerl", "headerr", "headerf", "footer", "footerl", "footerr", "footerf":
		return end, c.edge(name, i)
	case "field":
		return end, c.field(i)
	case "listtext", "pntext":
		return end, c.listPrefix(i)
	case "fldinst", "fldrslt":
		return -1, nil
	}
	if skipWords[name] {
		return end, nil
	}
	return -1, nil
}

// symbol handles \\ \{ \} \'hh and the rest.
func (c *conv) symbol(t token) {
	if c.skipLeft > 0 {
		c.skipLeft--
		return
	}
	switch t.name {
	case "'":
		c.text([]byte{byte(t.n)})
	case "\\", "{", "}":
		c.addText(t.name)
	case "~":
		c.addText("\u00a0")
	case "_":
		c.addText("\u2011")
	case "-":
		c.atom("<w:softHyphen/>")
	}
}

// text keeps bytes in the file's code page. They are read together, because one
// letter of a two byte code page may come as two of them.
func (c *conv) text(b []byte) {
	if c.skipLeft > 0 {
		if len(b) <= c.skipLeft {
			c.skipLeft -= len(b)
			return
		}
		b = b[c.skipLeft:]
		c.skipLeft = 0
	}
	if len(b) == 0 {
		return
	}
	c.raw = append(c.raw, b...)
	if len(c.raw) >= 1<<16 {
		c.flushRaw()
	}
}

func (c *conv) flushRaw() {
	if len(c.raw) == 0 {
		return
	}
	b := c.raw
	c.raw = nil
	c.addText(c.decode(b))
}

func (c *conv) word(t token) {
	switch t.name {
	case "par":
		c.endPara()
	case "line", "softline":
		c.atom("<w:br/>")
	case "tab":
		c.atom("<w:tab/>")
	case "page":
		c.atom(`<w:br w:type="page"/>`)
	case "column":
		c.atom(`<w:br w:type="column"/>`)
	case "u":
		c.unicode(t)
	case "sect":
		c.sect()
	case "sectd":
		c.secv = c.docv
	case "trowd":
		c.rowDef()
	case "cellx":
		c.cellx(t)
	case "cell":
		c.cellEnd(1)
	case "row":
		c.rowEnd(1)
	case "nestcell":
		c.cellEnd(max(2, c.st.pap.itap))
	case "nestrow":
		c.rowEnd(max(2, c.st.pap.itap))
	case "chpgn":
		c.pageNumber()
	case "emdash":
		c.addText("\u2014")
	case "endash":
		c.addText("\u2013")
	case "bullet":
		c.addText("\u2022")
	case "lquote":
		c.addText("\u2018")
	case "rquote":
		c.addText("\u2019")
	case "ldblquote":
		c.addText("\u201c")
	case "rdblquote":
		c.addText("\u201d")
	case "emspace":
		c.addText("\u2003")
	case "enspace":
		c.addText("\u2002")
	case "qmspace":
		c.addText("\u2005")
	case "zwj":
		c.addText("\u200d")
	case "zwnj":
		c.addText("\u200c")
	case "bin", "chftn", "chtime", "chdate", "chdpl", "chdpa", "chpgnx", "sectnum":
		// nothing that shows on the page as text we can copy
	}
}

// unicode takes the letters of \uN, two at a time for pairs.
func (c *conv) unicode(t token) {
	r := rune(0xFFFD)
	if t.hasN {
		if t.n < 0 {
			t.n += 65536
		}
		if t.n >= 0 && t.n <= 0x10FFFF {
			r = rune(t.n)
		}
	}
	c.skipLeft = c.st.uc
	if c.high != 0 {
		high := c.high
		c.high = 0
		if r >= 0xDC00 && r <= 0xDFFF {
			r = 0x10000 + (high-0xD800)<<10 + (r - 0xDC00)
		} else {
			c.addText(string(high))
		}
	}
	if r >= 0xD800 && r <= 0xDBFF {
		c.high = r
		return
	}
	if r >= 0xDC00 && r <= 0xDFFF {
		r = 0xFFFD
	}
	if f := c.fontAt(c.st.chp.font); r >= 0xF020 && r <= 0xF0FF && (f == nil || !f.symbol()) {
		// A letter of a symbol font, in a font that has none.
		if s := map[rune]rune{0xF0B7: '•', 0xF0A7: '▪', 0xF0D8: '➢', 0xF0FC: '✓', 0xF0E0: '→'}[r]; s != 0 {
			r = s
		} else if r < 0xF07F {
			r -= 0xF000
		}
	}
	c.addText(string(r))
}

// addText puts decoded letters on the open run, starting a new one when the look
// of the text has changed. The high half of a pair from \\u that never finds its
// low half is written out, not kept for ever.
func (c *conv) addText(s string) {
	if s == "" {
		return
	}
	if c.high != 0 {
		high := c.high
		c.high = 0
		c.addText(string(high))
	}
	p := c.paraNow()
	if p.has && p.chp == c.st.chp {
		p.buf.WriteString(s)
		return
	}
	c.closeRun()
	p.chp = c.st.chp
	p.buf.WriteString(s)
	p.has = true
}

// atom adds a run that is one element, such as a tab or a break.
func (c *conv) atom(xml string) {
	c.flushRaw()
	c.closeRun()
	p := c.paraNow()
	c.put(p, "<w:r>"+c.rPr(c.st.chp)+xml+"</w:r>")
}

// put adds a run to a paragraph and counts it.
func (c *conv) put(p *paraBlock, run string) {
	*c.wrote += len(run)
	p.parts = append(p.parts, run)
}

func (c *conv) closeRun() {
	c.flushRaw()
	p := c.para
	if p == nil || !p.has {
		return
	}
	s := p.buf.String()
	p.buf.Reset()
	p.has = false
	if s == "" {
		return
	}
	c.put(p, "<w:r>"+c.rPr(p.chp)+`<w:t xml:space="preserve">`+escape(compose(s))+`</w:t></w:r>`)
}

func (c *conv) paraNow() *paraBlock {
	if c.para == nil {
		c.para = &paraBlock{pap: c.st.pap}
		*c.wrote += 400 // its memory; 250 000 of them are some 5000 pages
		if len(c.prefix) > 0 {
			c.para.parts = c.prefix
			c.prefix = nil
		}
	}
	return c.para
}

// endPara closes a paragraph at \par, which always makes one, empty or not.
// The properties of the paragraph are the ones in force there.
func (c *conv) endPara() {
	c.closeRun()
	p := c.paraNow()
	p.pap, p.mark = c.st.pap, c.st.chp
	c.para = nil
	c.emit(p, c.depth(p.pap))
}

func (c *conv) flushPara() {
	c.closeRun()
	if c.para == nil {
		return
	}
	p := c.para
	c.para = nil
	p.mark = p.chp
	c.emit(p, c.depth(p.pap))
}

func (c *conv) sect() {
	c.flushPara()
	c.settle(0)
	pr := c.sectPr(c.secv, c.hdrs, c.ftrs)
	c.hdrs, c.ftrs = nil, nil
	if n := len(c.blocks); n > 0 {
		if p, ok := c.blocks[n-1].(*paraBlock); ok && p.sect == "" {
			p.sect = pr
			return
		}
	}
	c.blocks = append(c.blocks, &paraBlock{sect: pr, mark: chp{font: -1, size: 2}})
}

func (c *conv) finish() {
	c.settle(0)
	if len(c.blocks) == 0 {
		c.blocks = append(c.blocks, &paraBlock{mark: chp{font: -1}})
	}
	var b strings.Builder
	c.writeBlocks(&b, c.blocks)
	b.WriteString(c.sectPr(c.secv, c.hdrs, c.ftrs))
	c.doc.Body.WriteString(b.String())
}

func (c *conv) fontAt(i int) *font {
	if i < 0 {
		i = c.defFont
	}
	if i < 0 || i >= len(c.fonts) {
		return nil
	}
	return &c.fonts[i]
}

func (c *conv) colorAt(i int) string {
	if i <= 0 || i >= len(c.colors) {
		return ""
	}
	return c.colors[i]
}

func (c *conv) size(n int) int {
	if n <= 0 {
		return 24
	}
	return min(n, 3276)
}

// compose joins the combining marks that code page 1258 leaves on Vietnamese.
func compose(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return norm.NFC.String(s)
		}
	}
	return s
}

// plainText is the instruction of a field, which is never shown.
func (c *conv) plainText(lo, hi int) string {
	var b strings.Builder
	for i := lo; i < hi; i++ {
		t := c.d.tk[i]
		switch t.kind {
		case tText:
			b.Write(t.text)
		case tSymbol:
			if t.name == "'" {
				b.WriteByte(byte(t.n))
			}
		case tGroupOpen: // only \* groups are not part of it
			if n := i + 1; n < hi && c.d.tk[n].kind == tSymbol && c.d.tk[n].name == "*" {
				i = c.d.match[i]
			}
		}
	}
	return strings.TrimSpace(b.String())
}
