package odtdocx

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// chp is what a run looks like.
type chp struct {
	font   string // family name
	size   float64
	csFont string // for scripts of the complex type, such as Arabic
	csSize float64
	asFont string // for Chinese, Japanese and Korean
	asSize float64
	bold   bool
	italic bool
	caps   bool
	small  bool
	strike bool
	hidden bool
	ul     string // w:u value; "" means none
	ulCol  string
	color  string // RRGGBB
	bg     string
	vert   string // "superscript" or "subscript"
	space  float64
	rtl    bool
}

func (c *chp) clone() *chp {
	d := *c
	return &d
}

func (c *chp) eq(o *chp) bool { return *c == *o }

// border is one side of a frame.
type border struct {
	w     float64 // points
	kind  string  // single, double, dashed, dotted, or "" for none
	color string
	pad   float64 // points
}

type tab struct {
	pos    float64
	kind   string // left, right, center, decimal, clear
	leader string
}

// pp is what a paragraph looks like.
type pp struct {
	align   string
	left    float64
	right   float64
	first   float64 // negative hangs
	before  float64
	after   float64
	line    float64 // points for exact and at-least, otherwise a multiplier
	rule    string  // auto, exact, atLeast
	bg      string
	sides   [4]border // top, right, bottom, left
	keepNex bool
	keepLin bool
	brkPage bool
	brkNext bool // fo:break-after
	widow   bool
	tight   bool // no space between paragraphs of one style
	pageNum int  // the page number to start with, or 0
	master  string
	tabs    []tab
	outline int
	rtl     bool
}

// style is one style: of a paragraph, of text, of a table and so on.
type style struct {
	parent string
	auto   bool // made for the text at hand, not named by a person
	node   *node
}

var serif = regexp.MustCompile(`(?i)serif|roman|times|cambria|georgia|garamond|palatino|book|century sch|minion|baskerville|caslon|bodoni|didot|merriweather|playfair|\blora\b`)

// readStyles fills the tables from a part that holds office:styles,
// office:automatic-styles or office:master-styles.
func (d *doc) readStyles(root *node) {
	for _, decl := range root.kidsOf("font-face-decls") {
		for _, f := range decl.kidsOf("font-face") {
			name, family := f.a("style:name"), f.a("svg:font-family")
			if name == "" || family == "" {
				continue
			}
			family = trimFont(family)
			d.fonts[name] = family
			kind := f.a("style:font-family-generic")
			// LibreOffice writes "roman" for every font it does not know.
			if kind == "roman" && !serif.MatchString(family) {
				kind = ""
			}
			d.out.Font(family, kind)
		}
	}
	for _, g := range root.kidsOf("styles") {
		d.scanStyles(g, false)
		for _, c := range g.kidsOf("notes-configuration") {
			if c.a("text:note-class") == "endnote" && c.a("style:num-format") == "1" {
				d.endsPr = `<w:endnotePr><w:numFmt w:val="decimal"/></w:endnotePr>`
			}
		}
		if o := g.kid("outline-style"); o != nil {
			d.heads = &listState{levels: d.readLevels(o)}
		}
	}
	for _, g := range root.kidsOf("automatic-styles") {
		d.scanStyles(g, true)
	}
	for _, g := range root.kidsOf("master-styles") {
		for _, m := range g.kidsOf("master-page") {
			name := m.a("style:name")
			if name == "" {
				continue
			}
			if _, ok := d.masters[name]; ok {
				continue
			}
			mp := masterPage{layout: m.a("style:page-layout-name"), next: m.a("style:next-style-name")}
			for name, to := range map[string]**node{"header": &mp.header, "footer": &mp.footer, "header-left": &mp.headerLeft,
				"footer-left": &mp.footerLeft, "header-first": &mp.headerFirst, "footer-first": &mp.footerFirst} {
				if e := m.kid(name); e != nil && e.a("style:display") != "false" {
					*to = e
				}
			}
			if mp.headerLeft != nil || mp.footerLeft != nil {
				d.out.EvenOdd = true
			}
			d.masters[name] = mp
			d.order = append(d.order, name)
		}
	}
	for _, g := range root.kidsOf("automatic-styles") {
		for _, l := range g.kidsOf("page-layout") {
			if name := l.a("style:name"); name != "" {
				if _, ok := d.layouts[name]; !ok {
					d.layouts[name] = l
				}
			}
		}
	}
}

// scanStyles reads the styles of a part.
func (d *doc) scanStyles(g *node, auto bool) {
	for _, s := range g.kidsOf("style") {
		name, family := s.a("style:name"), s.a("style:family")
		if name == "" {
			continue
		}
		d.styles[family+"\x00"+name] = &style{parent: s.a("style:parent-style-name"), auto: auto, node: s}
	}
	for _, s := range g.kidsOf("list-style") {
		if name := s.a("style:name"); name != "" {
			d.styles["list\x00"+name] = &style{node: s}
		}
	}
	for _, s := range g.kidsOf("default-style") {
		if family := s.a("style:family"); family != "" {
			if _, ok := d.defs[family]; !ok {
				d.defs[family] = s
			}
		}
	}
}

// trimFont drops the quotes of a font family list and takes the first name.
func trimFont(v string) string {
	v = strings.Trim(strings.TrimSpace(v), "'\"")
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = strings.Trim(strings.TrimSpace(v[:i]), "'\"")
	}
	return v
}

// chain gives the ancestors of a style from the root down to the style itself,
// so that a later node wins over an earlier one. Loops are cut.
func (d *doc) chain(family, name string) []*node {
	var out []*node
	seen := map[string]bool{}
	for i := 0; name != "" && i < 24 && !seen[name]; i++ {
		seen[name] = true
		s := d.styles[family+"\x00"+name]
		if s == nil {
			break
		}
		out = append([]*node{s.node}, out...)
		name = s.parent
	}
	return out
}

// styleNode gives the element of a style, or nil when the file has none.
func (d *doc) styleNode(family, name string) *node {
	if s := d.styles[family+"\x00"+name]; s != nil {
		return s.node
	}
	return nil
}

// merged gives the properties of a style with those it inherits. defs asks for
// those of the whole document too.
func (d *doc) merged(family, name string, defs bool) *node {
	out := &node{attr: map[string]string{}}
	add := func(s *node) {
		for _, k := range s.kids {
			if k.name == family+"-properties" {
				for key, v := range k.attr {
					out.attr[key] = v
				}
				out.kids = append(out.kids, k.kids...)
			}
		}
	}
	if def := d.defs[family]; defs && def != nil {
		add(def)
	}
	for _, s := range d.chain(family, name) {
		add(s)
	}
	return out
}

// paraProps resolves what a paragraph of the element n looks like.
func (d *doc) paraProps(n *node) (*pp, *chp) {
	p := &pp{rule: "auto", line: 1}
	c := &chp{size: 12, font: "Times New Roman"}
	if def := d.defs["paragraph"]; def != nil {
		d.applyPP(p, def.kid("paragraph-properties"))
		d.applyTP(c, def.kid("text-properties"))
	}
	for _, s := range d.chain("paragraph", n.a("text:style-name")) {
		d.applyPP(p, s.kid("paragraph-properties"))
		d.applyTP(c, s.kid("text-properties"))
		if m, ok := s.attr["style:master-page-name"]; ok {
			p.master = m
		}
	}
	if v := n.a("text:outline-level"); v != "" {
		p.outline = num(v, 0)
	}
	return p, c
}

// runProps resolves a span on top of the properties it inherits.
func (d *doc) runProps(base *chp, styleName string) *chp {
	c := base.clone()
	for _, s := range d.chain("text", styleName) {
		d.applyTP(c, s.kid("text-properties"))
	}
	return c
}

// applyTP reads text properties into c.
func (d *doc) applyTP(c *chp, tp *node) {
	if tp == nil {
		return
	}
	if v := tp.a("style:font-name"); v != "" {
		c.font = d.font(v)
	} else if v := tp.a("fo:font-family"); v != "" {
		c.font = trimFont(v)
	}
	if v := tp.a("style:font-name-asian"); v != "" {
		c.asFont = d.font(v)
	} else if v := tp.a("style:font-family-asian"); v != "" {
		c.asFont = trimFont(v)
	}
	if v := tp.a("style:font-size-asian"); v != "" {
		if k, ok := percent(v); ok {
			c.asSize *= k
		} else if pt, ok := length(v); ok {
			c.asSize = pt
		}
	}
	if v := tp.a("style:font-name-complex"); v != "" {
		c.csFont = d.font(v)
	} else if v := tp.a("style:font-family-complex"); v != "" {
		c.csFont = trimFont(v)
	}
	if v := tp.a("style:font-size-complex"); v != "" {
		if k, ok := percent(v); ok {
			c.csSize *= k
		} else if pt, ok := length(v); ok {
			c.csSize = pt
		}
	}
	if v := tp.a("fo:font-size"); v != "" {
		if k, ok := percent(v); ok {
			c.size *= k
		} else if pt, ok := length(v); ok {
			c.size = pt
		}
	}
	switch v := tp.a("fo:font-weight"); v {
	case "bold", "bolder", "600", "700", "800", "900":
		c.bold = true
	case "normal", "lighter", "100", "200", "300", "400", "500":
		c.bold = false
	}
	switch v := tp.a("fo:font-style"); v {
	case "italic", "oblique":
		c.italic = true
	case "normal":
		c.italic = false
	}
	switch tp.a("style:text-underline-style") {
	case "", "none":
		if tp.a("style:text-underline-style") != "" {
			c.ul = ""
		}
	case "solid", "double", "dotted", "dashed", "long-dash", "dot-dash", "dot-dot-dash", "wave":
		c.ul = underline(tp.a("style:text-underline-style"), tp.a("style:text-underline-type"))
	}
	if col := color(tp.a("style:text-underline-color")); col != "" {
		c.ulCol = col
	}
	switch tp.a("style:text-line-through-style") {
	case "", "none":
		if tp.a("style:text-line-through-style") != "" {
			c.strike = false
		}
	default:
		c.strike = true
	}
	if tp.a("style:use-window-font-color") == "true" {
		c.color = ""
	} else if v := color(tp.a("fo:color")); v != "" {
		c.color = v
	}
	switch v := tp.a("fo:background-color"); v {
	case "":
	default:
		c.bg = color(v)
	}
	if v := tp.a("style:text-position"); v != "" {
		// "super 58%", or how far up or down: "-33% 58%"
		up, _ := percent(strings.Fields(v + " x")[0])
		switch {
		case strings.HasPrefix(v, "super"), up > 0:
			c.vert = "superscript"
		case strings.HasPrefix(v, "sub"), up < 0:
			c.vert = "subscript"
		default:
			c.vert = ""
		}
	}
	switch tp.a("fo:text-transform") {
	case "uppercase":
		c.caps = true
	case "none":
		c.caps = false
	}
	switch tp.a("fo:font-variant") {
	case "small-caps":
		c.small = true
	case "normal":
		c.small = false
	}
	if pt, ok := length(tp.a("fo:letter-spacing")); ok {
		c.space = pt
	} else if tp.a("fo:letter-spacing") == "normal" {
		c.space = 0
	}
	switch tp.a("text:display") {
	case "none":
		c.hidden = true
	case "true", "always":
		c.hidden = false
	}
}

// underline maps an ODF underline to the value of w:u.
func underline(style, kind string) string {
	if kind == "double" || style == "double" {
		return "double"
	}
	switch style {
	case "dotted", "dot-dash", "dot-dot-dash":
		return "dotted"
	case "dashed", "long-dash":
		return "dashed"
	case "wave":
		return "wave"
	}
	return "single"
}

// font gives the family of a font-face name.
func (d *doc) font(name string) string {
	if f := d.fonts[name]; f != "" {
		return f
	}
	return name
}

// applyPP reads paragraph properties into p.
func (d *doc) applyPP(p *pp, np *node) {
	if np == nil {
		return
	}
	switch v := np.a("style:writing-mode"); {
	case strings.HasPrefix(v, "rl"):
		p.rtl = true
	case strings.HasPrefix(v, "lr"):
		p.rtl = false
	}
	switch v := np.a("fo:text-align"); v {
	case "start", "end", "center":
		p.align = v
	case "left":
		p.align = "start"
		if p.rtl {
			p.align = "end"
		}
	case "right":
		p.align = "end"
		if p.rtl {
			p.align = "start"
		}
	case "justify":
		p.align = "both"
	}
	if pt, ok := length(np.a("fo:margin")); ok {
		p.left, p.right, p.before, p.after = pt, pt, pt, pt
	}
	if pt, ok := length(np.a("fo:margin-left")); ok {
		p.left = pt
	}
	if pt, ok := length(np.a("fo:margin-right")); ok {
		p.right = pt
	}
	if pt, ok := length(np.a("fo:margin-top")); ok {
		p.before = pt
	}
	if pt, ok := length(np.a("fo:margin-bottom")); ok {
		p.after = pt
	}
	if pt, ok := length(np.a("fo:text-indent")); ok {
		p.first = pt
	}
	if v := np.a("fo:line-height"); v != "" {
		switch {
		case v == "normal":
			p.rule, p.line = "auto", 1
		case strings.Contains(v, "%"):
			if k, ok := percent(v); ok {
				p.rule, p.line = "auto", k
			}
		default:
			if pt, ok := length(v); ok && pt > 0 {
				p.rule, p.line = "exact", pt
			}
		}
	}
	if pt, ok := length(np.a("style:line-height-at-least")); ok {
		if p.rule, p.line = "atLeast", pt; pt <= 0 {
			p.rule, p.line = "auto", 1
		}
	}
	switch v := np.a("fo:background-color"); v {
	case "":
	default:
		p.bg = color(v)
	}
	readBox(np, &p.sides)
	if v := np.a("fo:keep-with-next"); v != "" {
		p.keepNex = v != "auto"
	}
	if v := np.a("fo:keep-together"); v != "" {
		p.keepLin = v != "auto"
	}
	if v := np.a("fo:break-before"); v != "" {
		p.brkPage = v == "page"
	}
	if v := np.a("fo:break-after"); v != "" {
		p.brkNext = v == "page"
	}
	if v := np.a("fo:widows"); v != "" {
		p.widow = num(v, 0) > 1
	}
	if v := np.a("style:contextual-spacing"); v != "" {
		p.tight = v == "true"
	}
	if v := np.a("style:page-number"); v != "" {
		p.pageNum = max(num(v, 0), 0)
	}
	if stops := np.kid("tab-stops"); stops != nil {
		p.tabs = nil
		for _, s := range stops.kidsOf("tab-stop") {
			pos, ok := length(s.a("style:position"))
			if !ok {
				continue
			}
			p.tabs = append(p.tabs, tab{pos: pos, kind: tabKind(s.a("style:type")), leader: leader(s.a("style:leader-style"))})
			if len(p.tabs) > 60 {
				break
			}
		}
	}
}

func tabKind(v string) string {
	switch v {
	case "right", "center", "char", "decimal":
		if v == "decimal" || v == "char" {
			return "decimal"
		}
		return v
	}
	return "left"
}

func leader(v string) string {
	switch v {
	case "dotted":
		return "dot"
	case "solid":
		return "underscore"
	case "dash", "long-dash":
		return "hyphen"
	}
	return "none"
}

// readBorder reads "0.5pt solid #000000".
func readBorder(v string) border {
	b := border{kind: "single"}
	for _, f := range strings.Fields(v) {
		switch {
		case f == "none", f == "hidden":
			return border{}
		case f == "double", f == "dashed", f == "dotted":
			b.kind = f
		default:
			if pt, ok := length(f); ok {
				b.w = pt
			} else if col := color(f); col != "" {
				b.color = col
			}
		}
	}
	return b
}

// xml gives the w:pPr of a paragraph. mark
// is what the paragraph mark looks like; it sets the height of a line that has
// no runs of its own.
func (p *pp) xml(mark *chp) string {
	var b strings.Builder
	if p.keepNex {
		b.WriteString("<w:keepNext/>")
	}
	if p.keepLin {
		b.WriteString("<w:keepLines/>")
	}
	if p.brkPage {
		b.WriteString("<w:pageBreakBefore/>")
	}
	if !p.widow {
		b.WriteString(`<w:widowControl w:val="0"/>`)
	}
	left, right := p.left, p.right
	if bd := (box{p.sides}); bd.any() {
		b.WriteString(bd.xml("pBdr"))
		// Here the border stands at the indent; in Word the text does.
		if s := p.sides[1]; s.kind != "" {
			right += s.pad + s.w
		}
		if s := p.sides[3]; s.kind != "" {
			left += s.pad + s.w
		}
	}
	if p.bg != "" {
		fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, p.bg)
	}
	if len(p.tabs) > 0 {
		b.WriteString("<w:tabs>")
		for _, t := range p.tabs {
			fmt.Fprintf(&b, `<w:tab w:val="%s" w:leader="%s" w:pos="%d"/>`, t.kind, t.leader, twips(t.pos))
		}
		b.WriteString("</w:tabs>")
	}
	if p.rtl {
		b.WriteString("<w:bidi/>")
	}
	var sp strings.Builder
	if p.before != 0 {
		fmt.Fprintf(&sp, ` w:before="%d"`, twips(p.before))
	}
	if p.after != 0 {
		fmt.Fprintf(&sp, ` w:after="%d"`, twips(p.after))
	}
	switch p.rule {
	case "exact", "atLeast":
		fmt.Fprintf(&sp, ` w:line="%d" w:lineRule="%s"`, twips(p.line), p.rule)
	default:
		if p.line != 1 && p.line > 0 {
			fmt.Fprintf(&sp, ` w:line="%d" w:lineRule="auto"`, int(p.line*240+0.5))
		}
	}
	if sp.Len() > 0 {
		b.WriteString("<w:spacing" + sp.String() + "/>")
	}
	var ind strings.Builder
	if left != 0 {
		fmt.Fprintf(&ind, ` w:left="%d"`, twips(left))
	}
	if right != 0 {
		fmt.Fprintf(&ind, ` w:right="%d"`, twips(right))
	}
	if p.first > 0 {
		fmt.Fprintf(&ind, ` w:firstLine="%d"`, twips(p.first))
	} else if p.first < 0 {
		fmt.Fprintf(&ind, ` w:hanging="%d"`, twips(-p.first))
	}
	if p.tight {
		b.WriteString("<w:contextualSpacing/>")
	}
	if ind.Len() > 0 {
		b.WriteString("<w:ind" + ind.String() + "/>")
	}
	if p.align != "" && p.align != "start" {
		// In Word "right" is the end of a line in either direction.
		fmt.Fprintf(&b, `<w:jc w:val="%s"/>`, strings.Replace(p.align, "end", "right", 1))
	}
	if mark != nil {
		b.WriteString(mark.rpr())
	}
	return "<w:pPr>" + b.String() + "</w:pPr>"
}

// box is the four borders of a paragraph, a table or a cell.
type box struct{ sides [4]border }

func (b box) any() bool {
	for _, s := range b.sides {
		if s.kind != "" {
			return true
		}
	}
	return false
}

// xml writes the borders, sized in eighths of a point.
func (b box) xml(tag string) string {
	var s strings.Builder
	s.WriteString("<w:" + tag + ">")
	names := [4]string{"top", "right", "bottom", "left"}
	for i, side := range b.sides {
		if side.kind == "" {
			continue
		}
		width := side.w
		if side.kind == "double" { // the width is that of both lines and the gap
			width /= 3
		}
		sz := min(max(int(width*8+0.5), 2), 96)
		col := side.color
		if col == "" {
			col = "000000"
		}
		fmt.Fprintf(&s, `<w:%s w:val="%s" w:sz="%d" w:space="%d" w:color="%s"/>`, names[i], side.kind, sz, min(max(int(side.pad+0.5), 0), 31), col)
	}
	s.WriteString("</w:" + tag + ">")
	return s.String()
}

// rpr gives the w:rPr of a run, or "" when it has nothing to say.
func (c *chp) rpr() string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	if c.font != "" || c.csFont != "" {
		f, cs := ooxml.Escape(c.font), ooxml.Escape(c.csFont)
		if cs == "" {
			cs = f
		}
		fmt.Fprintf(&b, `<w:rFonts w:ascii="%s" w:hAnsi="%s" w:cs="%s"`, f, f, cs)
		if c.asFont != "" {
			fmt.Fprintf(&b, ` w:eastAsia="%s"`, ooxml.Escape(c.asFont))
		}
		b.WriteString("/>")
	}
	if c.bold {
		b.WriteString("<w:b/><w:bCs/>")
	}
	if c.italic {
		b.WriteString("<w:i/><w:iCs/>")
	}
	if c.caps {
		b.WriteString("<w:caps/>")
	}
	if c.small {
		b.WriteString("<w:smallCaps/>")
	}
	if c.strike {
		b.WriteString("<w:strike/>")
	}
	if c.color != "" {
		fmt.Fprintf(&b, `<w:color w:val="%s"/>`, c.color)
	}
	if c.space != 0 {
		fmt.Fprintf(&b, `<w:spacing w:val="%d"/>`, twips(c.space))
	}
	sz, csSz := int(c.size*2+0.5), int(c.csSize*2+0.5)
	if csSz == 0 {
		csSz = sz
	}
	if sz > 0 && sz < 1638 {
		fmt.Fprintf(&b, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, sz, max(csSz, 2))
	}
	if c.ul != "" {
		if c.ulCol != "" {
			fmt.Fprintf(&b, `<w:u w:val="%s" w:color="%s"/>`, c.ul, c.ulCol)
		} else {
			fmt.Fprintf(&b, `<w:u w:val="%s"/>`, c.ul)
		}
	}
	if c.vert != "" {
		fmt.Fprintf(&b, `<w:vertAlign w:val="%s"/>`, c.vert)
	}
	if c.bg != "" {
		fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, c.bg)
	}
	if c.rtl {
		b.WriteString("<w:rtl/>")
	}
	if b.Len() == 0 {
		return ""
	}
	return "<w:rPr>" + b.String() + "</w:rPr>"
}
