package odppptx

import (
	"strconv"
	"strings"
)

// textCtx is where the words of one shape come from: its graphic style, whose
// text properties stand behind the words, and its text style.
type textCtx struct {
	graphic string // draw:style-name
	text    string // draw:text-style-name
}

// textBlock writes the paragraphs of a container, with the box of the shape that
// holds them. It tells whether any word shows.
func (p *page) textBlock(container, owner *nd, ch chain) (string, bool) {
	sc := textCtx{owner.a("draw:style-name"), owner.a("draw:text-style-name")}
	var b strings.Builder
	shown := false
	p.flow(container, &b, -1, "", sc, &shown)
	if !shown {
		return "", false
	}
	return `<p:txBody>` + p.bodyPr(ch) + `<a:lstStyle/>` + b.String() + `</p:txBody>`, true
}

// flow walks the blocks of text of a container, at one level of a list.
func (p *page) flow(n *nd, b *strings.Builder, lvl int, list string, sc textCtx, shown *bool) {
	for _, k := range n.kids {
		if p.d.work++; p.d.work > maxWork {
			return
		}
		switch k.name {
		case "p", "h":
			p.paragraph(k, b, lvl, list, sc, shown)
		case "list":
			name := k.a("text:style-name")
			if name == "" {
				name = list
			}
			for _, item := range k.kids {
				if item.name == "list-item" || item.name == "list-header" {
					p.flow(item, b, min(lvl+1, 8), name, sc, shown)
				}
			}
		case "list-item", "list-header", "section":
			p.flow(k, b, lvl, list, sc, shown)
		case "numbered-paragraph":
			p.paragraph(k, b, int(clampN(k.Int("text:list-level", 1)-1, 0, 8)), k.a("text:style-name"), sc, shown)
		}
	}
}

// paragraph writes one a:p. The level is -1 outside a list.
func (p *page) paragraph(n *nd, b *strings.Builder, lvl int, list string, sc textCtx, shown *bool) {
	lvl = max(lvl, 0)
	para := n.a("text:style-name")
	c := p.d.text("", para, sc.text, sc.graphic)
	if list == "" {
		list = c.graphic("style:list-style-name")
	}
	lv := p.d.listLevel(list, lvl)
	if lv == nil && lvl > 0 {
		lv = p.d.listLevel(list, 0)
	}
	b.WriteString(`<a:p>`)
	b.WriteString(p.pPr(c, lv, lvl))
	p.inline(n, b, c, sc, shown)
	b.WriteString(`</a:p>`)
}

// pPr writes what a paragraph says about itself and the mark that starts it.
func (p *page) pPr(c chain, lv *nd, lvl int) string {
	var b strings.Builder
	b.WriteString(`<a:pPr`)
	if lvl > 0 {
		b.WriteString(` lvl="` + strconv.Itoa(lvl) + `"`)
	}
	marL, indent := 0.0, 0.0
	if lv != nil {
		lp := lv.find("list-level-properties")
		marL = emuOf(lp.a("text:space-before"), 0)
		indent = -emuOf(lp.a("text:min-label-width"), 0)
		marL += -indent
	}
	if marL == 0 {
		marL = emuOf(c.para("fo:margin-left"), 0)
		indent = emuOf(c.para("fo:text-indent"), 0)
	}
	if marL != 0 {
		b.WriteString(` marL="` + num(clamp(marL)) + `"`)
	}
	if indent != 0 {
		b.WriteString(` indent="` + num(clamp(indent)) + `"`)
	}
	if a := align(c.para("fo:text-align")); a != "" {
		b.WriteString(` algn="` + a + `"`)
	}
	b.WriteString(`>`)
	if h := c.para("fo:line-height"); h != "" && h != "normal" {
		if v, ok := share(h); ok {
			b.WriteString(`<a:lnSpc><a:spcPct val="` + num(clamp(v*100000)) + `"/></a:lnSpc>`)
		} else if v, ok := length(h, 0); ok && v > 0 {
			b.WriteString(`<a:lnSpc><a:spcPts val="` + num(clamp(v*100/emuPt)) + `"/></a:lnSpc>`)
		}
	}
	for _, side := range [][2]string{{"fo:margin-top", "spcBef"}, {"fo:margin-bottom", "spcAft"}} {
		v, ok := length(c.para(side[0]), 0)
		if !ok || v <= 0 {
			continue
		}
		b.WriteString(`<a:` + side[1] + `><a:spcPts val="` + num(clamp(v*100/emuPt)) + `"/></a:` + side[1] + `>`)
	}
	b.WriteString(bulletOf(lv))
	b.WriteString(p.rPr(c, "defRPr"))
	b.WriteString(`</a:pPr>`)
	return b.String()
}

// bulletOf writes the mark that starts a paragraph of a list, or the lack of one.
func bulletOf(lv *nd) string {
	if lv == nil {
		return ""
	}
	tp := lv.find("text-properties")
	var b strings.Builder
	if rgb, ok := colour(tp.a("fo:color")); ok {
		b.WriteString(`<a:buClr>` + colourXML(rgb, 1) + `</a:buClr>`)
	}
	if v, ok := share(tp.a("fo:font-size")); ok {
		b.WriteString(`<a:buSzPct val="` + num(clampN(int64(v*100000), 1000, 400000)) + `"/>`)
	}
	switch lv.name {
	case "list-level-style-bullet":
		mark, font := bulletChar(lv.a("text:bullet-char"), tp.a("fo:font-family"))
		if mark == "" {
			return `<a:buNone/>`
		}
		if font != "" {
			b.WriteString(`<a:buFont typeface="` + esc(font) + `"/>`)
		}
		b.WriteString(`<a:buChar char="` + esc(mark) + `"/>`)
	case "list-level-style-number":
		b.WriteString(`<a:buAutoNum type="` + numKind(lv.a("style:num-format"), lv.a("style:num-suffix")) + `"/>`)
	}
	return b.String()
}

// bulletChar gives the mark that a list style asks for, as a character that a
// reader draws. A mark of a font of pictures is given by the letter behind it,
// so that the reader can look up the picture that the letter stands for.
func bulletChar(mark, family string) (string, string) {
	if mark == "" {
		return "", ""
	}
	r := []rune(mark)[0]
	if strings.Contains(strings.ToLower(family), "wingdings") && r >= 0xF000 && r <= 0xF0FF {
		return string(rune(r - 0xF000)), "Wingdings"
	}
	if r < ' ' {
		return "", ""
	}
	return mark, ""
}

// numKind turns the way a file numbers a list into what DrawingML calls it.
func numKind(format, suffix string) string {
	var kind string
	switch format {
	case "a":
		kind = "alphaLc"
	case "A":
		kind = "alphaUc"
	case "i":
		kind = "romanLc"
	case "I":
		kind = "romanUc"
	default:
		kind = "arabic"
	}
	switch suffix {
	case ".", "..":
		return kind + "Period"
	case ")":
		return kind + "ParenR"
	case "()", "(.)":
		return kind + "ParenBoth"
	}
	return kind + "Plain"
}

// inline writes the runs of one paragraph.
func (p *page) inline(n *nd, b *strings.Builder, c chain, sc textCtx, shown *bool) {
	for _, k := range n.kids {
		switch k.name {
		case "":
			p.run(k.text, b, c, shown)
		case "s":
			p.run(strings.Repeat(" ", int(min(max(k.Int("text:c", 1), 1), 200))), b, c, shown)
		case "tab":
			p.run("\t", b, c, shown)
		case "line-break":
			p.run("\n", b, c, shown)
		case "span", "a", "ruby-base":
			p.inline(k, b, append(p.d.chain(k.a("text:style-name")), c...), sc, shown)
		case "page-number":
			p.run(strconv.Itoa(p.number), b, c, shown)
		case "ruby-text", "annotation", "note", "bookmark", "bookmark-start", "bookmark-end":
		default: // fields of other kinds show what they had
			p.run(plain(k.raw()), b, c, shown)
		}
	}
}

// run writes one word of a paragraph with the look of the chain that it takes.
func (p *page) run(text string, b *strings.Builder, c chain, shown *bool) {
	if text == "" {
		return
	}
	p.d.work++
	switch c.textp("fo:text-transform") {
	case "uppercase":
		text = strings.ToUpper(text)
	case "lowercase":
		text = strings.ToLower(text)
	}
	if strings.TrimSpace(text) != "" {
		*shown = true
	}
	b.WriteString(`<a:r>`)
	b.WriteString(p.rPr(c, "rPr"))
	b.WriteString(`<a:t>` + esc(text) + `</a:t></a:r>`)
}

// rPr writes the look of a run, or the default look of a paragraph.
func (p *page) rPr(c chain, tag string) string {
	var b strings.Builder
	b.WriteString(`<a:` + tag)
	b.WriteString(` sz="` + num(clampN(int64(min(c.size()*100, 400000)), 100, 400000)) + `"`)
	if c.bold() {
		b.WriteString(` b="1"`)
	}
	if c.italic() {
		b.WriteString(` i="1"`)
	}
	if u := c.textp("style:text-underline-style"); u != "" && u != "none" {
		b.WriteString(` u="sng"`)
	}
	if s := c.textp("style:text-line-through-style"); s != "" && s != "none" {
		b.WriteString(` strike="sngStrike"`)
	}
	if c.textp("fo:font-variant") == "small-caps" {
		b.WriteString(` cap="small"`)
	}
	if base := textPosition(c.textp("style:text-position")); base != 0 {
		b.WriteString(` baseline="` + num(base) + `"`)
	}
	if v, ok := length(c.textp("fo:letter-spacing"), 0); ok && v != 0 {
		b.WriteString(` spc="` + num(clamp(v/emuPt)) + `"`)
	}
	b.WriteString(`>`)
	if rgb, ok := colour(c.textp("fo:color")); ok {
		b.WriteString(`<a:solidFill>` + colourXML(rgb, 1) + `</a:solidFill>`)
	}
	if f := p.d.font(c); f != "" {
		b.WriteString(`<a:latin typeface="` + esc(f) + `"/>`)
	}
	b.WriteString(`</a:` + tag + `>`)
	return b.String()
}

// textPosition turns the raise of a super- or subscript into what a reader
// wants, in thousandths of a percent of the size of the text.
func textPosition(v string) int64 {
	if v == "" {
		return 0
	}
	f := numbers(v, 1)
	if len(f) == 0 || f[0] == 0 {
		return 0
	}
	if f[0] > 0 {
		return 30000
	}
	return -25000
}

// bodyPr writes what a shape says about its box and the text in it.
func (p *page) bodyPr(c chain) string {
	var b strings.Builder
	b.WriteString(`<a:bodyPr`)
	for _, a := range [][2]string{{"lIns", "fo:padding-left"}, {"tIns", "fo:padding-top"},
		{"rIns", "fo:padding-right"}, {"bIns", "fo:padding-bottom"}} {
		def := float64(91440)
		if a[0] == "tIns" || a[0] == "bIns" {
			def = 45720
		}
		b.WriteString(` ` + a[0] + `="` + num(clampN(emu(c.graphic(a[1]), int64(def)), 0, 1<<28)) + `"`)
	}
	anchor := "t"
	switch c.graphic("draw:textarea-vertical-align") {
	case "middle":
		anchor = "ctr"
	case "bottom":
		anchor = "b"
	case "justify":
		anchor = "just"
	}
	b.WriteString(` anchor="` + anchor + `"`)
	if c.graphic("fo:wrap-option") == "no-wrap" {
		b.WriteString(` wrap="none"`)
	} else {
		b.WriteString(` wrap="square"`)
	}
	b.WriteString(`/>`)
	return b.String()
}

// listLevel gives the node that a level of a list style describes.
func (d *doc) listLevel(name string, lvl int) *nd {
	ls := d.sheet[name]
	if ls == nil || ls.name != "list-style" {
		return nil
	}
	for _, k := range ls.kids {
		if !strings.HasPrefix(k.name, "list-level-style") {
			continue
		}
		if int(clampN(k.Int("text:level", 1), 1, 10))-1 == lvl {
			return k
		}
	}
	return nil
}

func clampN(v, lo, hi int64) int64 { return max(lo, min(hi, v)) }
