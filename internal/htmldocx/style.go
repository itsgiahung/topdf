package htmldocx

import (
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// style is what the elements inside take over. Sizes are in points.
type style struct {
	font                             string
	size, line, indent               float64 // line: lines, or points when negative
	bold, italic, under, strike, pre bool
	color, back, align, raised       string
	wide                             bool // back fills the paragraph, not only the text
}

// box is what an element has for itself.
type box struct {
	top, bottom, left, width     float64
	hidden, plain, before, after bool // plain: a list without signs; before, after: a new page there
	centre                       bool
	ownTop, ownBottom            bool // the page says top, bottom
	back, valign                 string
	edges                        [4]string // top, left, bottom, right: attributes of a border
}

// tagStyle is what a tag means before any CSS.
func tagStyle(tag string, n *html.Node, st *style, b *box) {
	switch tag {
	case "b", "strong", "dt":
		st.bold = true
	case "i", "em", "cite", "address":
		st.italic = true
	case "u", "ins":
		st.under = true
	case "s", "strike", "del":
		st.strike = true
	case "sup":
		st.raised = "superscript"
	case "sub":
		st.raised = "subscript"
	case "mark":
		st.back = "FFFF00"
	case "small":
		st.size *= 0.83
	case "code", "tt", "kbd":
		st.font = "Courier New"
	case "pre":
		st.font, st.size, st.pre = "Courier New", 10, true
	case "center":
		st.align = "center"
	case "th":
		st.bold, st.align = true, "center"
	case "p", "dl":
		b.top, b.bottom = 14, 14 // what Word gives a web page
	case "h1", "h2", "h3", "h4", "h5", "h6":
		st.bold, st.size = true, headings[tag]
		b.top, b.bottom = 14, 14
	case "ul", "ol":
		b.left = 36
		if n.Parent != nil && n.Parent.Data != "li" {
			b.top, b.bottom = 14, 14
		}
	case "li":
		b.plain = n.Parent != nil && strings.Contains(strings.ReplaceAll(attr(n.Parent, "style"), " ", ""), ":none")
	case "blockquote", "dd":
		b.left = 36
	case "font":
		if v := attr(n, "face"); v != "" {
			st.font = fontName(v, st.font)
		}
		if v := colour(attr(n, "color")); v != "" {
			st.color = v
		}
	}
	switch v := strings.ToLower(attr(n, "align")); v {
	case "left", "right", "center", "justify":
		if tag != "table" && tag != "img" {
			st.align = strings.Replace(v, "justify", "both", 1)
		}
	}
	switch tag {
	case "table", "tr", "td", "th":
		if v := colour(attr(n, "bgcolor")); v != "" { // else that of the row stays
			b.back = v
		}
		b.valign = attr(n, "valign")
		b.centre = attr(n, "align") == "center"
		if v := attr(n, "width"); v != "" {
			st.decl("width", v, st.size, 451, b)
		}
	}
}

// cssRule is one selector of a style sheet: the words before the last, which
// are of elements around, and the declarations.
type cssRule struct {
	around []string
	text   string
}

// rules reads the style sheets of a page, by the last word of each selector.
// shortcut: "a > b" counts as "a b", and pseudo-classes are left out; enough
// for pages made by programs, not for the web at large.
func (w *writer) rules(n *html.Node) {
	if n.Type == html.ElementNode && n.Data == "style" && n.FirstChild != nil {
		text := comments.ReplaceAllString(n.FirstChild.Data, "")
		for _, rule := range rule.FindAllStringSubmatch(text, 5000) {
			for _, sel := range strings.Split(rule[1], ",") {
				words := strings.Fields(strings.ReplaceAll(sel, ">", " "))
				if len(words) == 0 || strings.ContainsAny(sel, "@:[+~*") {
					continue
				}
				last := len(words) - 1
				if key := strings.ToLower(words[last]); len(w.css[key]) < 200 && last < 10 {
					w.css[key] = append(w.css[key], cssRule{words[:last], rule[2] + ";"})
				}
			}
		}
	}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		w.rules(k)
	}
}

var (
	comments = regexp.MustCompile(`(?s)/\*.*?\*/|<!--|-->`)
	rule     = regexp.MustCompile(`([^{}]*)\{([^{}]*)\}`)
)

// found gives the declarations for an element, the strongest last.
func (w *writer) found(n *html.Node) string {
	out := ""
	if len(w.css) > 0 {
		classes := strings.Fields(strings.ToLower(attr(n, "class")))
		classes = classes[:min(len(classes), 20)]
		add := func(key string) {
			for _, r := range w.css[key] {
				if w.inside(n, r.around) {
					out += r.text
				}
			}
		}
		add(n.Data)
		for _, c := range classes {
			add("." + c)
		}
		for _, c := range classes {
			add(n.Data + "." + c)
		}
		if id := attr(n, "id"); id != "" {
			add("#" + strings.ToLower(id))
		}
	}
	return out + attr(n, "style")
}

// inside tells whether an element stands in others that the words name, the
// nearest last. The steps count as output, so a hostile page ends.
func (w *writer) inside(n *html.Node, words []string) bool {
	for n = n.Parent; n != nil && len(words) > 0 && *w.room > 0; n = n.Parent {
		*w.room--
		if named(n, strings.ToLower(words[len(words)-1])) {
			words = words[:len(words)-1]
		}
	}
	return len(words) == 0
}

// named tells whether a word such as "table", ".a" or "td.a" is of an element.
func named(n *html.Node, word string) bool {
	if tag, id, ok := strings.Cut(word, "#"); ok {
		return (tag == "" || tag == n.Data) && strings.EqualFold(attr(n, "id"), id)
	}
	tag, class, ok := strings.Cut(word, ".")
	if tag != "" && tag != n.Data {
		return false
	}
	return !ok || strings.Contains(" "+strings.ToLower(attr(n, "class"))+" ", " "+class+" ")
}

func (st *style) decls(text string, outer, page float64, b *box) {
	for _, d := range strings.Split(text, ";") {
		if key, v, ok := strings.Cut(d, ":"); ok {
			v = strings.TrimSpace(strings.Replace(v, "!important", "", 1))
			st.decl(strings.ToLower(strings.TrimSpace(key)), v, outer, page, b)
		}
	}
	if b.back != "" {
		st.back, st.wide = b.back, true
	}
}

// decl takes one declaration. outer is the size of the text around, page the
// width that percents are of.
func (st *style) decl(key, v string, outer, page float64, b *box) {
	low := strings.ToLower(v)
	size := func(of float64) (float64, bool) { return length(low, st.size, of) }
	switch key {
	case "font-family":
		st.font = fontName(v, st.font)
	case "font-size":
		if n, ok := length(low, outer, outer); ok && n >= 1 && n <= 400 {
			st.size = n
		}
	case "font-weight":
		n, _ := strconv.Atoi(low)
		st.bold = n >= 600 || strings.HasPrefix(low, "bold")
	case "font-style":
		st.italic = low == "italic" || low == "oblique"
	case "text-decoration", "text-decoration-line":
		st.under = strings.Contains(low, "underline")
		st.strike = strings.Contains(low, "line-through")
	case "text-align":
		switch low {
		case "left", "right", "center":
			st.align = low
		case "justify":
			st.align = "both"
		}
	case "text-indent":
		if n, ok := size(page); ok {
			st.indent = n
		}
	case "line-height":
		if n, err := strconv.ParseFloat(low, 64); err == nil && n > 0 && n < 20 {
			st.line = n
		} else if n, ok := strings.CutSuffix(low, "%"); ok {
			if n, err := strconv.ParseFloat(n, 64); err == nil && n > 0 && n < 2000 {
				st.line = n / 100
			}
		} else if n, ok := size(st.size); ok && n > 0 {
			st.line = -n
		}
	case "color":
		if c := colour(low); c != "" {
			st.color = c
		}
	case "background", "background-color":
		for _, word := range append([]string{low}, strings.Fields(low)...) {
			if c := colour(word); c != "" {
				b.back = c
				break
			}
		}
	case "vertical-align":
		switch low {
		case "super":
			st.raised = "superscript"
		case "sub":
			st.raised = "subscript"
		default:
			b.valign = low
		}
	case "display":
		b.hidden = low == "none"
	case "white-space":
		st.pre = strings.HasPrefix(low, "pre")
	case "width":
		if n, ok := size(page); ok && n > 0 {
			b.width = min(n, 1500)
		}
	case "margin":
		four := strings.Fields(low)
		if len(four) == 0 || len(four) > 4 {
			return
		}
		side := func(i int) string { // a side left out is as the one across, or the top
			for ; i >= len(four); i = max(0, i-2) {
			}
			return four[i]
		}
		if len(four) < 2 {
			side = func(int) string { return four[0] }
		}
		for i, name := range []string{"margin-top", "margin-right", "margin-bottom", "margin-left"} {
			st.decl(name, side(i), outer, page, b)
		}
	case "margin-top":
		if n, ok := size(page); ok {
			b.top, b.ownTop = max(0, n), true
		}
	case "margin-bottom":
		if n, ok := size(page); ok {
			b.bottom, b.ownBottom = max(0, n), true
		}
	case "margin-left":
		if b.centre = low == "auto"; !b.centre {
			if n, ok := size(page); ok {
				b.left = max(0, min(n, page/2))
			}
		}
	case "border", "border-top", "border-left", "border-bottom", "border-right":
		line := border(low)
		for i, name := range []string{"border-top", "border-left", "border-bottom", "border-right"} {
			if key == "border" || key == name {
				b.edges[i] = line
			}
		}
	case "list-style", "list-style-type":
		b.plain = strings.Contains(low, "none")
	case "page-break-before", "break-before":
		b.before = low == "always" || low == "page"
	case "page-break-after", "break-after":
		b.after = low == "always" || low == "page"
	}
}

// length reads a CSS length as points. A percent is of the last argument.
func length(v string, em, of float64) (float64, bool) {
	for _, u := range []struct {
		name string
		by   float64
	}{{"pt", 1}, {"px", 0.75}, {"rem", 12}, {"em", em}, {"cm", 72 / 2.54}, {"mm", 72 / 25.4}, {"in", 72}, {"%", of / 100}, {"", 0.75}} {
		if n, ok := strings.CutSuffix(v, u.name); ok {
			f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			return f * u.by, err == nil && f > -1e5 && f < 1e5
		}
	}
	return 0, false
}

// colour gives RRGGBB, or "" for what is none.
func colour(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if hex, ok := strings.CutPrefix(v, "#"); ok {
		if len(hex) == 3 {
			hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
		}
		if _, err := strconv.ParseUint(hex, 16, 32); err != nil || len(hex) != 6 {
			return ""
		}
		return strings.ToUpper(hex)
	}
	if in, ok := strings.CutPrefix(v, "rgb("); ok {
		parts := strings.Split(strings.TrimSuffix(in, ")"), ",")
		out := ""
		for _, p := range parts {
			n, err := strconv.ParseUint(strings.TrimSpace(p), 10, 8)
			if err != nil || len(parts) != 3 {
				return ""
			}
			out += strings.ToUpper(strconv.FormatUint(0x100|n, 16)[1:])
		}
		return out
	}
	for _, r := range v {
		if r < 'a' || r > 'z' {
			return ""
		}
	}
	rgb, _, ok := (&ooxml.Theme{}).Color(&ooxml.Node{Name: "prstClr", Attrs: []xml.Attr{{Name: xml.Name{Local: "val"}, Value: v}}}, nil, "")
	if !ok || v == "" {
		return ""
	}
	return rgb
}

// fontName is the first font of a list, unless that is only a kind of font.
func fontName(list, old string) string {
	name, _, _ := strings.Cut(list, ",")
	switch name = strings.Trim(strings.TrimSpace(name), `"'`); strings.ToLower(name) {
	case "", "inherit", "initial":
		return old
	case "serif":
		return "Times New Roman"
	case "sans-serif", "system-ui", "-apple-system":
		return "Arial"
	case "monospace":
		return "Courier New"
	}
	return name
}

// border gives the attributes of a line such as "1px solid #000".
func border(v string) string {
	width, rgb := 0.75, "auto"
	for _, word := range strings.Fields(v) {
		if word == "none" || word == "hidden" {
			return ""
		}
		if n, ok := length(word, 12, 0); ok {
			width = n
		} else if c := colour(word); c != "" {
			rgb = c
		}
	}
	if width <= 0 {
		return ""
	}
	kind := "single"
	for _, k := range []string{"dotted", "dashed", "double"} {
		if strings.Contains(v, k) {
			kind = k
		}
	}
	return ` w:val="` + kind + `" w:sz="` + strconv.Itoa(int(max(2, min(width*8, 96)))) + `" w:space="0" w:color="` + rgb + `"`
}

func (b *box) borders() string {
	out := ""
	for i, side := range []string{"top", "left", "bottom", "right"} {
		if b.edges[i] != "" {
			out += `<w:` + side + b.edges[i] + `/>`
		}
	}
	if out == "" {
		return ""
	}
	return `<w:tcBorders>` + out + `</w:tcBorders>`
}

func (b *box) vertical() string {
	switch b.valign {
	case "top", "bottom":
		return b.valign
	case "baseline", "text-top":
		return "top"
	}
	return "center" // of the cells of a web page
}

// xml gives the w:rPr.
func (st style) xml() string {
	var b strings.Builder
	font := ooxml.Escape(st.font)
	b.WriteString(`<w:rPr><w:rFonts w:ascii="` + font + `" w:hAnsi="` + font + `" w:cs="` + font + `"/>`)
	for _, f := range []struct {
		on   bool
		name string
	}{{st.bold, "b"}, {st.italic, "i"}, {st.strike, "strike"}} {
		if f.on {
			b.WriteString(`<w:` + f.name + `/>`)
		}
	}
	if st.color != "" {
		b.WriteString(`<w:color w:val="` + st.color + `"/>`)
	}
	b.WriteString(`<w:sz w:val="` + strconv.Itoa(int(max(2, st.size*2+0.5))) + `"/>`)
	if st.under {
		b.WriteString(`<w:u w:val="single"/>`)
	}
	if st.back != "" && !st.wide {
		b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + st.back + `"/>`)
	}
	if st.raised != "" {
		b.WriteString(`<w:vertAlign w:val="` + st.raised + `"/>`)
	}
	return b.String() + `</w:rPr>`
}

func (st style) lines() string {
	if st.line < 0 {
		return `w:line="` + twips(-st.line) + `" w:lineRule="atLeast"`
	}
	return `w:line="` + strconv.Itoa(int(st.line*240)) + `" w:lineRule="auto"`
}
