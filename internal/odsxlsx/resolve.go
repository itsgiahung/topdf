package odsxlsx

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/odppptx"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// book is one .ods in the making.
type book struct {
	f            *ooxml.File
	nodes        int
	faces        map[string]fontRec    // font-face name → its name and kind
	styles       map[string]*el        // family "\x00" name → style:style
	defs         map[string]*el        // family → style:default-style
	data         map[string]*el        // data style name → its element
	masters      map[string]*el        // style:master-page by name
	layouts      map[string]*el        // style:page-layout by name
	cache        map[string]*props     // cell style name → its look
	condCache    map[string][]condRule // cell style name → its conditional formats
	codes        map[string]string     // data style name → Excel format code
	xf           *table
	base         props           // the look of the default cell style
	cells        int             // cells made so far
	charts       int             // charts written so far
	numbers      map[*el]int     // of what is drawn, as odppptx.Shapes counts it
	shapes       *odppptx.Shapes // nil when nothing is drawn
	drawingCount int             // drawings written so far
	sheets       []*sheet
}

func newBook(f *ooxml.File) *book {
	return &book{nodes: maxNodes, f: f, faces: map[string]fontRec{}, numbers: map[*el]int{}, styles: map[string]*el{}, defs: map[string]*el{},
		data: map[string]*el{}, masters: map[string]*el{}, layouts: map[string]*el{},
		cache: map[string]*props{}, condCache: map[string][]condRule{}, codes: map[string]string{}, xf: newTable()}
}

var dataStyles = map[string]bool{
	"number-style": true, "currency-style": true, "percentage-style": true, "date-style": true,
	"time-style": true, "boolean-style": true, "text-style": true,
}

// readStyles takes the styles of one part: styles.xml or the automatic styles
// of content.xml.
func (b *book) readStyles(root *el) {
	if root == nil {
		return
	}
	for _, e := range b.styleElems(root) {
		switch {
		case e.name == "style":
			name, fam := e.attr("name"), e.attr("family")
			if name != "" && fam != "" {
				b.styles[fam+"\x00"+name] = e
			}
		case e.name == "default-style":
			if fam := e.attr("family"); fam != "" {
				b.defs[fam] = e
			}
		case dataStyles[e.name]:
			if name := e.attr("name"); name != "" {
				b.data[name] = e
			}
		case e.name == "master-page":
			if name := e.attr("name"); name != "" {
				b.masters[name] = e
			}
		case e.name == "font-face":
			name, fam := e.attr("name"), strings.Trim(strings.Trim(e.attr("font-family"), "'"), `\"`)
			if name != "" && fam != "" {
				b.faces[name] = fontRec{name: fam, family: map[string]byte{"roman": 1, "swiss": 2, "modern": 3}[e.attr("font-family-generic")]}
			}
		case e.name == "page-layout":
			if name := e.attr("name"); name != "" {
				b.layouts[name] = e
			}
		}
	}
}

// styleElems lists the styles of a part, also when they are inside the
// office:styles and office:automatic-styles containers of styles.xml.
func (b *book) styleElems(root *el) []*el {
	var out []*el
	var walk func(n *el, depth int)
	walk = func(n *el, depth int) {
		if depth > 2 {
			return
		}
		for _, k := range n.kids {
			switch k.name {
			case "styles", "automatic-styles", "master-styles", "font-face-decls":
				walk(k, depth+1)
			default:
				out = append(out, k)
			}
		}
	}
	walk(root, 0)
	return out
}

// chain gives the styles of a family from the one nearest the default up to
// the named one. Loops and long chains stop at the limit.
func (b *book) chain(family, name string) []*el {
	var up []*el
	seen := map[string]bool{}
	for i := 0; name != "" && i < maxChain; i++ {
		if seen[name] {
			break
		}
		seen[name] = true
		st := b.styles[family+"\x00"+name]
		if st == nil {
			break
		}
		up = append(up, st)
		name = st.attr("parent-style-name")
	}
	for i, j := 0, len(up)-1; i < j; i, j = i+1, j-1 {
		up[i], up[j] = up[j], up[i]
	}
	return up
}

// cellProps gives the look of a cell style by its name, through its parents.
func (b *book) cellProps(name string) *props {
	if p, ok := b.cache[name]; ok {
		return p
	}
	p := &props{}
	*p = b.base
	if len(b.chain("table-cell", name)) == 0 {
		if name != "Default" {
			p = b.cellProps("Default")
		}
		b.cache[name] = p
		return p
	}
	data := ""
	for _, st := range b.chain("table-cell", name) {
		b.applyCell(p, st)
		if v := st.attr("data-style-name"); v != "" {
			data = v
		}
	}
	if data != "" {
		p.num = b.dataCode(data)
	}
	if p.src == "value" {
		p.align = ""
	}
	b.cache[name] = p
	return p
}

// applyCell puts the properties of one style over a look.
func (b *book) applyCell(p *props, st *el) {
	b.applyText(&p.font, st.kid("text-properties"))
	if cp := st.kid("table-cell-properties"); cp != nil {
		if v := cp.attr("background-color"); v != "" {
			p.fill = colour(v)
		}
		if v := cp.attr("border"); cp.has("border") {
			p.border = [4]edge{borderStyle(v), borderStyle(v), borderStyle(v), borderStyle(v)}
		}
		for i, name := range [4]string{"border-left", "border-right", "border-top", "border-bottom"} {
			if cp.has(name) {
				p.border[i] = borderStyle(cp.attr(name))
			}
		}
		if cp.has("wrap-option") {
			p.wrap = cp.attr("wrap-option") == "wrap"
		}
		if cp.has("shrink-to-fit") {
			p.shrink = cp.flagAttr("shrink-to-fit", false)
		}
		if cp.has("vertical-align") {
			switch cp.attr("vertical-align") {
			case "top":
				p.valign = "top"
			case "middle":
				p.valign = "center"
			case "bottom", "automatic":
				p.valign = ""
			}
		}
		if cp.has("text-align-source") {
			p.src = cp.attr("text-align-source")
		}
		if cp.has("rotation-angle") {
			p.rot = xlRotation(cp.attr("rotation-angle"))
		}
		if cp.attr("direction") == "ttb" {
			p.rot = 255 // one letter below the other
		}
	}
	if pp := st.kid("paragraph-properties"); pp != nil {
		if v := pp.attr("text-align"); v != "" {
			switch v {
			case "start", "left":
				p.align = "left"
			case "end", "right":
				p.align = "right"
			case "center":
				p.align = "center"
			case "justify":
				p.align = "justify"
			}
		}
		if v, ok := inch(pp.attr("margin-left")); ok {
			p.indent = int(v*1440/250 + .5)
			if p.indent > 250 {
				p.indent = 250
			}
		}
	}
}

// xlRotation turns an ODF rotation into Excel's.
func xlRotation(s string) int {
	v, _ := num(strings.TrimSuffix(s, "deg"))
	switch a := (int(v)%360 + 360) % 360; {
	case a <= 90:
		return a
	case a >= 270:
		return 90 + 360 - a
	}
	return 0 // Excel cannot turn text upside down
}

// applyText puts the text properties of one style over a font.
func (b *book) applyText(f *fontRec, e *el) {
	if e == nil {
		return
	}
	if v := e.attr("font-name"); v != "" {
		if face, ok := b.faces[v]; ok {
			f.name, f.family = face.name, face.family
		} else {
			f.name, f.family = v, 0
		}
	} else if v := e.attr("font-family"); v != "" {
		f.name, f.family = strings.Trim(v, `'"`), 0
	}
	if v, ok := points(e.attr("font-size")); ok && v > 0 {
		f.size = min(v, 409)
	}
	if e.has("font-weight") {
		w := e.attr("font-weight")
		bold, ok := num(w)
		f.bold = w == "bold" || (ok && bold >= 600)
	}
	if e.has("font-style") {
		s := e.attr("font-style")
		f.italic = s == "italic" || s == "oblique"
	}
	if e.has("text-underline-style") {
		s := e.attr("text-underline-style")
		f.underline = s != "none" && s != ""
	}
	if e.has("text-underline-type") {
		f.double = e.attr("text-underline-type") == "double"
	}
	if e.has("text-line-through-style") {
		s := e.attr("text-line-through-style")
		f.strike = s != "none" && s != ""
	}
	if e.has("color") {
		f.color = colour(e.attr("color"))
		if e.attr("color") == "transparent" {
			f.color = ""
		}
	}
	if e.has("text-position") {
		s := e.attr("text-position")
		switch {
		case strings.HasPrefix(s, "super"):
			f.super = 1
		case strings.HasPrefix(s, "sub"):
			f.super = 2
		default:
			f.super = 0
		}
	}
}

// runProps gives the font of a run that has its own text style.
func (b *book) runProps(base fontRec, name string) fontRec {
	f := base
	for _, st := range b.chain("text", name) {
		b.applyText(&f, st.kid("text-properties"))
	}
	return f
}

// masterOf gives the master page of a table style, or nil.
func (b *book) masterOf(tableStyle string) *el {
	m := b.masters["Default"]
	for _, st := range b.chain("table", tableStyle) {
		if own := b.masters[st.attr("master-page-name")]; own != nil {
			m = own
		}
	}
	return m
}
