package drawml

import (
	"encoding/xml"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Text: the a:txBody of a shape becomes paragraphs of the drawing. A property
// comes from the first that has it: the run, the paragraph, the shape's
// a:lstStyle, the placeholders of the layout and the master, the text styles of
// the master and the default style of the presentation, all by level.

// chain is what one paragraph reads its properties from, closest first.
type chain struct {
	pPr *ooxml.Node   // the paragraph's own a:pPr
	lv  []*ooxml.Node // the level's node of each source
}

func (ch chain) nodes() []*ooxml.Node {
	out := make([]*ooxml.Node, 0, len(ch.lv)+1)
	out = append(out, ch.pPr)
	return append(out, ch.lv...)
}

// attr gives the first value of a paragraph attribute.
func (ch chain) attr(name string) string {
	for _, n := range ch.nodes() {
		if v := n.Attr(name); v != "" {
			return v
		}
	}
	return ""
}

// kid gives the first child of a name.
func (ch chain) kid(name string) *ooxml.Node {
	for _, n := range ch.nodes() {
		if k := n.Kid(name); k != nil {
			return k
		}
	}
	return nil
}

// any gives the first child of any of the names, in the order of the sources.
func (ch chain) any(names ...string) *ooxml.Node {
	for _, n := range ch.nodes() {
		for _, name := range names {
			if k := n.Kid(name); k != nil {
				return k
			}
		}
	}
	return nil
}

// rprs gives the default run properties of each source, closest first.
func (ch chain) rprs() []*ooxml.Node {
	out := make([]*ooxml.Node, 0, len(ch.lv)+1)
	for _, n := range ch.nodes() {
		if k := n.Kid("defRPr"); k != nil {
			out = append(out, k)
		}
	}
	return out
}

// levelNodes gives the node of one level in each source.
func levelNodes(sources []*ooxml.Node, lvl int) []*ooxml.Node {
	name := "lvl" + strconv.Itoa(lvl+1) + "pPr"
	out := make([]*ooxml.Node, 0, len(sources))
	for _, s := range sources {
		n := s.Kid(name)
		if n == nil && lvl == 0 {
			n = s.Kid("defPPr")
		}
		out = append(out, n)
	}
	return out
}

// rlook is the look of a run: its own words, then the defaults of the paragraph.
// sz, when it is not 0, is the size to write, in hundredths of a point, after
// every scale has been applied.
type rlook struct {
	nodes  []*ooxml.Node
	sz     int64  // the size to write, in hundredths of a point, after every scale
	colour string // the colour to write, where the sources do not say one
}

func (c *Context) look(rPr *ooxml.Node, ch chain) rlook {
	nodes := make([]*ooxml.Node, 0, len(ch.lv)+2)
	if rPr != nil {
		nodes = append(nodes, rPr)
	}
	return rlook{nodes: append(nodes, ch.rprs()...)}
}

func (r rlook) attr(name string) string {
	for _, n := range r.nodes {
		if v := n.Attr(name); v != "" {
			return v
		}
	}
	return ""
}

func (r rlook) node(name string) *ooxml.Node {
	for _, n := range r.nodes {
		if n.Attr(name) != "" {
			return n
		}
	}
	return nil
}

func (r rlook) kid(name string) *ooxml.Node {
	for _, n := range r.nodes {
		if k := n.Kid(name); k != nil {
			return k
		}
	}
	return nil
}

// any gives the name of the first fill that a source of the look names.
func (r rlook) any(names ...string) string {
	for _, n := range r.nodes {
		for _, name := range names {
			if n.Kid(name) != nil {
				return name
			}
		}
	}
	return ""
}

// textBody turns the text of a shape into paragraphs. It tells whether anything
// would show: an empty placeholder is not drawn.
func (c *Context) textBody(tx *ooxml.Node, colour string) (string, bool) {
	if tx == nil || len(tx.All("p")) == 0 {
		return "", false
	}
	scale, reduce := int64(100000), int64(0)
	if na := tx.Kid("bodyPr", "normAutofit"); na != nil {
		scale = clampN(intOf(na, "fontScale", 100000), 1000, 100000)
		reduce = clampN(intOf(na, "lnSpcReduction", 0), 0, 100000)
	}
	sources := append([]*ooxml.Node{tx.Kid("lstStyle")}, c.Styles...)
	var counter numbering
	var b strings.Builder
	shown := false
	for i, p := range tx.All("p") {
		ch := chain{p.Kid("pPr"), nil}
		ch.lv = levelNodes(sources, int(clampN(ch.pPr.Int("lvl", 0), 0, 8)))
		text, wrote := c.paragraph(p, ch, &counter, colour, scale, reduce, i == 0)
		b.WriteString(text)
		shown = shown || wrote
	}
	return b.String(), shown
}

// styledText is textBody for a shape whose p:style names the colour of its text.
// That colour beats those of the master and of the presentation; a placeholder
// keeps what its layout and master say.
func (c *Context) styledText(tx *ooxml.Node, colour string) (string, bool) {
	if colour == "" || len(c.Heirs) > 0 {
		return c.textBody(tx, colour)
	}
	return c.textUnder(tx, &ooxml.Node{Name: "defRPr", Kids: []*ooxml.Node{solidColour(colour)}}, colour)
}

func solidColour(rgb string) *ooxml.Node {
	return &ooxml.Node{Name: "solidFill", Kids: []*ooxml.Node{{
		Name:  "srgbClr",
		Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: rgb}},
	}}}
}

// paragraph writes one w:p. The first of a box starts at its top, whatever space
// it asks for before it.
func (c *Context) paragraph(p *ooxml.Node, ch chain, counter *numbering, colour string, scale, reduce int64, first bool) (string, bool) {
	var b strings.Builder
	b.WriteString(`<w:p><w:pPr>`)

	if tabs := ch.kid("tabLst"); tabs != nil {
		var list strings.Builder
		for _, t := range tabs.All("tab") {
			pos := tw(intOf(t, "pos", 0))
			list.WriteString(`<w:tab w:val="left" w:pos="` + num(pos) + `"/>`)
		}
		if list.Len() > 0 {
			b.WriteString(`<w:tabs>` + list.String() + `</w:tabs>`)
		}
	}

	if ch.attr("rtl") == "1" {
		b.WriteString(`<w:bidi/>`)
	}

	var sp strings.Builder
	l := ch.kid("lnSpc")
	if l == nil && reduce > 0 {
		sp.WriteString(` w:line="` + num((100000-reduce)*240/100000) + `" w:lineRule="auto"`)
	} else if l != nil {
		if pct := l.Kid("spcPct"); pct != nil {
			v := clampN(intOf(pct, "val", 100000), 1000, 1000000)
			v = v * (100000 - reduce) / 100000
			sp.WriteString(` w:line="` + num(v*240/100000) + `" w:lineRule="auto"`)
		} else if pts := l.Kid("spcPts"); pts != nil {
			sp.WriteString(` w:line="` + num(clampN(intOf(pts, "val", 0), 0, 100000)*20/100) + `" w:lineRule="exact"`)
		}
	}
	for _, side := range [][2]string{{"spcBef", "before"}, {"spcAft", "after"}} {
		e := ch.kid(side[0])
		if e == nil || first && side[0] == "spcBef" {
			continue
		}
		if pts := e.Kid("spcPts"); pts != nil {
			sp.WriteString(` w:` + side[1] + `="` + num(clampN(intOf(pts, "val", 0), 0, 100000)*20/100) + `"`)
		} else if pct := e.Kid("spcPct"); pct != nil {
			sp.WriteString(` w:` + side[1] + `Lines="` + num(clampN(intOf(pct, "val", 0), 0, 1000000)/1000) + `"`)
		}
	}
	if sp.Len() > 0 {
		b.WriteString(`<w:spacing` + sp.String() + `/>`)
	}

	if left, indent := ch.attr("marL"), ch.attr("indent"); numberOK(left) || numberOK(indent) {
		var ind strings.Builder
		if numberOK(left) {
			ind.WriteString(` w:left="` + num(tw(clampN(intOf(ch.node("marL"), "marL", 0), -1<<28, 1<<28))) + `"`)
		}
		if v := clampN(intOf(ch.node("indent"), "indent", 0), -1<<28, 1<<28); numberOK(indent) && v != 0 {
			if v < 0 {
				ind.WriteString(` w:hanging="` + num(tw(-v)) + `"`)
			} else {
				ind.WriteString(` w:firstLine="` + num(tw(v)) + `"`)
			}
		}
		b.WriteString(`<w:ind` + ind.String() + `/>`)
	}

	jc := justify(ch.attr("algn"))
	if c.middle && (jc == "" || jc == "left") {
		jc = "center"
	}
	if jc != "" {
		b.WriteString(`<w:jc w:val="` + jc + `"/>`)
	}
	b.WriteString(c.rPrXML(c.look(p.Kid("endParaRPr"), ch), colour, scale))
	b.WriteString(`</w:pPr>`)

	shown := false
	written := false
	stack := func(text string, after bool) string {
		if !c.stacked {
			return text
		}
		text = strings.Join(strings.Split(text, ""), "\n")
		if after {
			return "\n" + text
		}
		return text
	}
	for _, k := range p.Kids {
		written = written || (k.Name == "r" || k.Name == "fld") && textOf(k.Kid("t")) != ""
	}
	if !written {
		// An empty paragraph has no bullet and takes no number.
	} else if bu, text, symbol := bullet(ch, counter); bu != nil {
		b.WriteString(c.bulletRun(ch, ch.textSize(p), text, colour, scale, symbol))
		shown = shown || text != ""
	}
	after := false
	for _, k := range p.Kids {
		switch k.Name {
		case "r":
			text := textOf(k.Kid("t"))
			if text == "" {
				continue
			}
			b.WriteString(c.textRun(k.Kid("rPr"), ch, stack(text, after), colour, scale))
			shown, after = true, true
		case "fld":
			text := textOf(k.Kid("t"))
			if kind := k.Attr("type"); kind == "slidenum" {
				text = strconv.Itoa(c.Number)
			} else if day, ok := dateText(kind, k.Kid("rPr").Attr("lang"), now()); ok {
				text = day
			}
			if text == "" {
				continue
			}
			b.WriteString(c.textRun(k.Kid("rPr"), ch, stack(text, after), colour, scale))
			shown, after = true, true
		case "br":
			b.WriteString(`<w:r>` + c.rPrXML(c.look(k.Kid("rPr"), ch), colour, scale) + `<w:br/></w:r>`)
		}
	}
	b.WriteString(`</w:p>`)
	return b.String(), shown
}

// textRun writes one run of text. The characters of a symbol font say so in
// a:sym, and the renderer draws them as such when the run has that font.
func (c *Context) textRun(rPr *ooxml.Node, ch chain, text, colour string, scale int64) string {
	look := c.rPrXML(c.look(rPr, ch), colour, scale)
	if sym := rPr.Kid("sym").Attr("typeface"); isSymbol(sym, text) {
		f := esc(sym)
		fonts := `<w:rFonts w:ascii="` + f + `" w:hAnsi="` + f + `" w:eastAsia="` + f + `" w:cs="` + f + `"/>`
		if i := strings.Index(look, "<w:rFonts"); i >= 0 {
			j := i + strings.Index(look[i:], "/>") + 2
			look = look[:i] + look[j:]
		}
		look = strings.Replace(look, "<w:rPr>", "<w:rPr>"+fonts, 1)
	}
	return `<w:r>` + look + textRuns(text) + `</w:r>`
}

// isSymbol says whether text is drawn with the symbol font sym: all of it is in
// the private area where such fonts keep their pictures, or it is a few plain
// characters of a font that has nothing but pictures at them.
func isSymbol(sym, text string) bool {
	if sym == "" || text == "" {
		return false
	}
	private, plain, n := true, true, 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		n++
		private = private && r >= 0xF000 && r <= 0xF0FF
		plain = plain && r <= 0xFF
	}
	name := strings.ToLower(sym)
	return n > 0 && private || n > 0 && plain && n <= 3 && (strings.HasPrefix(name, "wingdings") || name == "symbol" || name == "webdings")
}

// node gives the first source that has an attribute, so its number can be read.
func (ch chain) node(name string) *ooxml.Node {
	for _, n := range ch.nodes() {
		if n.Attr(name) != "" {
			return n
		}
	}
	return nil
}

// bullet gives the mark that starts a paragraph and its text, or nil. Its last
// answer says whether the mark comes from a font of pictures.
func bullet(ch chain, counter *numbering) (*ooxml.Node, string, bool) {
	lvl := int(clampN(ch.pPr.Int("lvl", 0), 0, 8))
	bu := ch.any("buNone", "buChar", "buAutoNum", "buBlip")
	// A number goes on from the one before only while the shape of the list
	// stays; anything else at its level ends the list, and those below it.
	kind := ""
	if bu != nil && bu.Name == "buAutoNum" {
		kind = bu.Attr("type")
	}
	if strings.HasPrefix(kind, "circleNum") {
		kind = "circleNum" // drawn alike, so they count on
	}
	if kind != counter.kind[lvl] {
		counter.n[lvl], counter.kind[lvl] = 0, kind
	}
	for i := lvl + 1; i < len(counter.n); i++ {
		counter.n[i], counter.kind[i] = 0, ""
	}
	if bu == nil {
		return nil, "", false
	}
	switch bu.Name {
	case "buChar":
		s, symbol := bu.Attr("char"), false
		if f := ch.kid("buFont"); f != nil && symbolFonts[strings.ToLower(f.Attr("typeface"))] {
			if r, ok := wingdings[firstRune(s)]; ok {
				s, symbol = string(r), true
			}
		}
		return bu, s, symbol
	case "buAutoNum":
		if counter.n[lvl] == 0 {
			counter.n[lvl] = clampN(intOf(bu, "startAt", 1), 1, 1000000) - 1
		}
		counter.n[lvl]++
		return bu, autoNum(kind, counter.n[lvl]), false
	}
	return nil, "", false
}

// pictureFont says whether a font has pictures where others have letters.
func pictureFont(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "wingdings") || name == "symbol" || name == "webdings"
}

// numbering is where the automatic numbers of a text body stand, by level.
type numbering struct {
	n    [9]int64
	kind [9]string
}

// bulletRun writes the mark of a paragraph and the tab after it. The mark takes
// its colour and its share of the size of the text it starts.
func (c *Context) bulletRun(ch chain, size int64, text, colour string, scale int64, symbol bool) string {
	if text == "" {
		return ""
	}
	r := c.look(nil, ch)
	// The mark has a font of its own; those of pictures were turned into the
	// same shapes of a text font.
	if f := ch.any("buFont", "buFontTx"); f != nil && f.Name == "buFont" && !symbol && !pictureFont(f.Attr("typeface")) {
		own := &ooxml.Node{Kids: []*ooxml.Node{{Name: "latin", Attrs: f.Attrs}}}
		r.nodes = append([]*ooxml.Node{own}, r.nodes...)
	}
	if clr := ch.kid("buClr"); clr != nil {
		if rgb, _, ok := c.Theme.Color(clr, c.Roles, ""); ok {
			r.colour = rgb
		}
	}
	if size > 0 {
		pct := clampN(intOf(ch.kid("buSzPct"), "val", 100000), 1000, 400000)
		// A mark is never bigger than its text, which would make the line taller
		// than PowerPoint keeps it. The shapes of a font of pictures fill less of
		// their box than the same shapes typed in a text font, so they show
		// smaller than the size says.
		share := int64(100)
		if symbol && text != "■" { // whose glyph is small already
			share = symbolShare
		}
		r.sz = max(1, min(size, size*pct/100000)*share/100*scale/100000)
	}
	// With no hanging indent the text starts right after the mark; a tab would
	// move it to the next stop and wrap the lines early.
	tab := `<w:tab/>`
	if n := ch.node("indent"); n == nil || intOf(n, "indent", 0) == 0 {
		tab = ""
	}
	return `<w:r>` + c.rPrXML(r, colour, scale) + textRuns(text) + tab + `</w:r>`
}

// textSize gives the size of the text of a paragraph, in hundredths of a point.
func (ch chain) textSize(p *ooxml.Node) int64 {
	for _, k := range p.Kids {
		if k.Name == "r" || k.Name == "fld" {
			if sz := intOf(k.Kid("rPr"), "sz", 0); sz > 0 {
				return sz
			}
		}
	}
	return 0 // the defaults of the paragraph answer for it
}

// rPrXML writes the look of a run.
func (c *Context) rPrXML(r rlook, colour string, scale int64) string {
	var b strings.Builder
	b.WriteString(`<w:rPr>`)
	latin, ea, cs := c.fontName(r.kid("latin")), c.fontName(r.kid("ea")), c.fontName(r.kid("cs"))
	if latin != "" || ea != "" || cs != "" {
		b.WriteString(`<w:rFonts`)
		for _, f := range [][2]string{{"ascii", latin}, {"hAnsi", latin}, {"eastAsia", ea}, {"cs", cs}} {
			if f[1] != "" {
				b.WriteString(` w:` + f[0] + `="` + esc(f[1]) + `"`)
			}
		}
		b.WriteString(`/>`)
	}
	for _, name := range []string{"b", "i"} {
		switch r.attr(name) {
		case "1", "true", "on":
			b.WriteString(`<w:` + name + `/>`)
		case "0", "false", "off":
			b.WriteString(`<w:` + name + ` w:val="0"/>`)
		}
	}
	switch r.attr("cap") {
	case "all":
		b.WriteString(`<w:caps/>`)
	case "small":
		b.WriteString(`<w:smallCaps/>`)
	}
	switch r.attr("strike") {
	case "sngStrike":
		b.WriteString(`<w:strike/>`)
	case "dblStrike":
		b.WriteString(`<w:dstrike/>`)
	}
	link := len(r.nodes) > 0 && r.nodes[0].Kid("hlinkClick") != nil
	if u := underline[r.attr("u")]; u != "" || link {
		if u == "" {
			u = "single"
		}
		b.WriteString(`<w:u w:val="` + u + `"/>`)
	}
	rgb := r.colour
	if rgb == "" {
		rgb = c.textColour(r, colour)
	}
	if link {
		rgb, _, _ = c.Theme.Color(&ooxml.Node{Name: "schemeClr", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: "hlink"}}}, c.Roles, "")
	}
	if rgb != "" {
		b.WriteString(`<w:color w:val="` + rgb + `"/>`)
	}
	if spc := r.attr("spc"); numberOK(spc) {
		b.WriteString(`<w:spacing w:val="` + num(clampN(intOf(r.node("spc"), "spc", 0), -100000, 100000)/5) + `"/>`)
	}
	half := r.sz / 50
	if half == 0 {
		size := int64(1800)
		if v := r.attr("sz"); numberOK(v) {
			size = clampN(intOf(r.node("sz"), "sz", 1800), 100, 400000)
		}
		half = size * scale / 100000 / 50
	}
	b.WriteString(`<w:sz w:val="` + num(max(1, half)) + `"/><w:szCs w:val="` + num(max(1, half)) + `"/>`)
	if mark := r.kid("highlight"); mark != nil {
		if v, _, ok := c.Theme.Color(mark, c.Roles, ""); ok {
			b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + v + `"/>`)
		}
	}
	if v := r.attr("baseline"); numberOK(v) {
		switch base := intOf(r.node("baseline"), "baseline", 0); {
		case base > 0:
			b.WriteString(`<w:vertAlign w:val="superscript"/>`)
		case base < 0:
			b.WriteString(`<w:vertAlign w:val="subscript"/>`)
		}
	}
	// The outline and the missing fill of WordArt letters, which Word writes in
	// its own w14 elements, after all the others.
	ln := r.kid("ln")
	if f := fillOf(ln); f != nil && f.Name != "noFill" {
		if v, _, ok := c.Theme.Color(f, c.Roles, ""); ok {
			width := clampN(intOf(ln, "w", 9525), 0, 1<<20)
			b.WriteString(`<w14:textOutline w14:w="` + num(width) + `"><w14:solidFill><w14:srgbClr w14:val="` + v + `"/></w14:solidFill></w14:textOutline>`)
			if r.any("solidFill", "gradFill", "noFill") == "noFill" {
				b.WriteString(`<w14:textFill><w14:noFill/></w14:textFill>`)
			}
		}
	}
	b.WriteString(`</w:rPr>`)
	return b.String()
}

// textColour gives the colour of text: its own, else the last resort.
func (c *Context) textColour(r rlook, fallback string) string {
	for _, n := range r.nodes {
		if f := fillOf(n); f != nil && f.Name != "noFill" { // a gradient gives its first colour
			if rgb, _, ok := c.Theme.Color(f, c.Roles, ""); ok {
				return rgb
			}
		}
	}
	return fallback
}

// fontName resolves a typeface, including the names of the theme's fonts.
func (c *Context) fontName(n *ooxml.Node) string {
	name, from := c.fontOf(n), n
	switch n.Attr("typeface") {
	case "+mj-lt":
		from = c.Theme.Node.Kid("themeElements", "fontScheme", "majorFont", "latin")
	case "+mn-lt":
		from = c.Theme.Node.Kid("themeElements", "fontScheme", "minorFont", "latin")
	}
	pitch, _ := strconv.Atoi(from.Attr("pitchFamily"))
	family := [16]string{1: "roman", 2: "swiss", 3: "modern"}[pitch>>4&15]
	if p := from.Attr("panose"); family == "" && len(p) > 4 && p[:3] == "020" {
		if family = "swiss"; p[3] >= '2' && p[3] <= '9' || p[3] == 'A' {
			family = "roman"
		}
	}
	c.Doc.Font(name, family)
	return name
}

// fontOf gives the name of a font, which may be one of the theme.
func (c *Context) fontOf(n *ooxml.Node) string {
	switch tf := n.Attr("typeface"); tf {
	case "":
		return ""
	case "+mj-lt":
		return c.Theme.Major
	case "+mn-lt":
		return c.Theme.Minor
	case "+mj-ea":
		return c.themeFont("majorFont", "ea")
	case "+mn-ea":
		return c.themeFont("minorFont", "ea")
	case "+mj-cs":
		return c.themeFont("majorFont", "cs")
	case "+mn-cs":
		return c.themeFont("minorFont", "cs")
	default:
		if strings.HasPrefix(tf, "+") {
			return ""
		}
		return tf
	}
}

func (c *Context) themeFont(kind, script string) string {
	return c.Theme.Node.Kid("themeElements", "fontScheme", kind, script).Attr("typeface")
}

// textRuns writes text with the tabs and line breaks that it holds.
func textRuns(text string) string {
	var b strings.Builder
	start := 0
	flush := func(to int) {
		if to > start {
			b.WriteString(`<w:t xml:space="preserve">` + esc(text[start:to]) + `</w:t>`)
		}
	}
	for i, r := range text {
		switch r {
		case '\t':
			flush(i)
			b.WriteString(`<w:tab/>`)
			start = i + 1
		case '\n', '\v', '\r':
			flush(i)
			b.WriteString(`<w:br/>`)
			start = i + 1
		}
	}
	flush(len(text))
	return b.String()
}

// firstRune gives the first character of a string, or 0.
func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// symbolFonts are the fonts whose characters are pictures; a bullet of them is
// written as the same shape in a normal font.
var symbolFonts = map[string]bool{"wingdings": true}

// symbolShare is how much of its size a mark of a symbol font is drawn with.
const symbolShare = 55

var wingdings = map[rune]rune{
	'l': '\u25CF', 'm': '\u25CB', 'n': '\u25A0', 'o': '\u25A1', 'p': '\u25AA',
	'q': '\u2751', 'u': '\u25C6', 'v': '\u2756', 'w': '\u25C6', 'x': '\u2610',
	'\u00a1': '\u25CB', '\u00b7': '\u2022', '\u00a7': '\u25A0', '\u00d8': '\u27A2',
	'\u00e0': '\u2190', '\u00e8': '\u2192', '\u00fc': '\u2713', '\u00fb': '\u2717',
}

var underline = map[string]string{
	"sng": "single", "dbl": "double", "heavy": "thick", "dotted": "dotted", "dottedHeavy": "dottedHeavy",
	"dash": "dash", "dashHeavy": "dashedHeavy", "dashLong": "longDash", "dashLongHeavy": "longDashHeavy",
	"dotDash": "dotDash", "dotDashHeavy": "dotDashHeavy", "dotDotDash": "dotDotDash",
	"wavy": "wave", "wavyHeavy": "wavyHeavy", "wavyDbl": "doubleWave", "words": "words",
}

func justify(algn string) string {
	switch algn {
	case "ctr":
		return "center"
	case "r":
		return "right"
	case "just", "justLow":
		return "both"
	case "dist", "thaiDist":
		return "distribute"
	case "l":
		return "left"
	}
	return ""
}

// autoNum writes the number of a paragraph in the shape that the file asks for.
func autoNum(kind string, n int64) string {
	// ① to ⑳, for the three ways Office draws a circle.
	if strings.HasPrefix(kind, "circleNum") && n >= 1 && n <= 20 {
		return string(rune('①' + n - 1))
	}
	var s string
	switch {
	case strings.HasPrefix(kind, "alphaLc"):
		s = letters(n, false)
	case strings.HasPrefix(kind, "alphaUc"):
		s = letters(n, true)
	case strings.HasPrefix(kind, "romanLc"):
		s = roman(n, false)
	case strings.HasPrefix(kind, "romanUc"):
		s = roman(n, true)
	default:
		s = strconv.FormatInt(n, 10)
	}
	switch {
	case strings.HasSuffix(kind, "ParenBoth"):
		return "(" + s + ")"
	case strings.HasSuffix(kind, "ParenR"):
		return s + ")"
	case strings.HasSuffix(kind, "Period"):
		return s + "."
	}
	return s
}

func letters(n int64, upper bool) string {
	if n < 1 || n > 26*26 {
		return strconv.FormatInt(n, 10)
	}
	s := string(rune('a' + (n-1)%26))
	if n > 26 {
		s = string(rune('a'+(n-1)/26-1)) + s
	}
	if upper {
		return strings.ToUpper(s)
	}
	return s
}

func roman(n int64, upper bool) string {
	if n < 1 || n > 3999 {
		return strconv.FormatInt(n, 10)
	}
	vals := []struct {
		v int64
		s string
	}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}}
	var b strings.Builder
	for _, x := range vals {
		for n >= x.v {
			b.WriteString(x.s)
			n -= x.v
		}
	}
	if upper {
		return strings.ToUpper(b.String())
	}
	return b.String()
}

// now is the day that date fields show.
var now = time.Now

// dateText writes a field of type datetime the way PowerPoint shows it: the day
// of today, in the US or Vietnamese form. ok is false for another field or
// language, whose saved text then stands.
func dateText(kind, lang string, t time.Time) (string, bool) {
	number, found := strings.CutPrefix(kind, "datetime")
	if !found {
		return "", false
	}
	n, _ := strconv.Atoi(number) // "datetime" alone is the short date
	switch lang {
	case "", "en-US":
		layouts := []string{"1/2/2006", "Monday, January 2, 2006", "2 January 2006", "January 2, 2006", "2-Jan-06",
			"January 06", "Jan-06", "1/2/2006 3:04 PM", "1/2/2006 3:04:05 PM", "15:04", "15:04:05", "3:04 PM", "3:04:05 PM"}
		if n < 0 || n > len(layouts) {
			return "", false
		}
		return t.Format(layouts[max(n, 1)-1]), true
	case "vi-VN", "vi":
		day := "ngày " + strconv.Itoa(t.Day()) + " tháng " + strconv.Itoa(int(t.Month())) + " năm " + strconv.Itoa(t.Year())
		month := "tháng " + strconv.Itoa(int(t.Month())) + " năm " + strconv.Itoa(t.Year())
		switch n {
		case 0, 1:
			return t.Format("02/01/2006"), true
		case 2:
			return [...]string{"Chủ Nhật", "Thứ Hai", "Thứ Ba", "Thứ Tư", "Thứ Năm", "Thứ Sáu", "Thứ Bảy"}[t.Weekday()] + ", " + day, true
		case 3, 4:
			return day, true
		case 5:
			return t.Format("2-1-06"), true
		case 6, 7:
			return month, true
		case 8:
			return t.Format("02/01/2006 15:04"), true
		case 9:
			return t.Format("02/01/2006 15:04:05"), true
		case 10, 12:
			return t.Format("15:04"), true
		case 11, 13:
			return t.Format("15:04:05"), true
		}
	}
	return "", false
}
