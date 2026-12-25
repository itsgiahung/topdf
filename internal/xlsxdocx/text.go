package xlsxdocx

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/h0rn3t/docx2pdf/document/fonts"
	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/itsgiahung/topdf/internal/docxpdf"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// inset is the space between the edge of a cell and its text, in points.
const inset = 1.0

// run is text of one look; own is nil where the font of the cell counts.
type run struct {
	text string
	own  *font
}

func textOf(runs []run) string {
	if len(runs) == 1 {
		return runs[0].text
	}
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.text)
	}
	return b.String()
}

// line is what stands side by side after breaking a text.
type line struct {
	runs   []run
	width  float64
	height float64
}

func heightOf(lines []line) (h float64) {
	for _, l := range lines {
		h += l.height
	}
	return h
}

// measurer knows how wide text will be, from fonts that are as wide as those
// the document names. room is how many characters it still measures: a small
// file can use one long text in a million cells.
type measurer struct {
	faces map[string]*face
	room  int
}

type face struct {
	font *sfnt.Font
	buf  sfnt.Buffer
	unit float64 // of an em
	line float64 // height, in em
	wide map[rune]float64
	real func(rune) (float64, bool) // the widths of the font itself, if known
}

var families = map[string]string{
	"arial": fonts.Sans, "helvetica": fonts.Sans, "liberation sans": fonts.Sans, "tahoma": fonts.Sans, "verdana": fonts.Sans,
	"times new roman": fonts.Serif, "times": fonts.Serif, "liberation serif": fonts.Serif, "cambria": fonts.Serif, "georgia": fonts.Serif,
	"courier new": fonts.Mono, "courier": fonts.Mono, "liberation mono": fonts.Mono, "consolas": fonts.Mono,
	"calibri": fonts.Carlito, "carlito": fonts.Carlito,
}

// looseness is how much wider than measured a text may turn out: the fonts that
// come along are as wide as four common ones, and any other is a guess.
func looseness(f font) float64 {
	if docxpdf.Widths(strings.ToLower(f.name), f.bold, f.italic) != nil {
		return 1
	}
	switch strings.ToLower(f.name) {
	case "arial", "times new roman", "courier new", "calibri", "carlito", "liberation sans", "liberation serif", "liberation mono":
		return 1
	}
	return 1.05
}

func (m *measurer) face(f font) *face {
	family := families[strings.ToLower(f.name)]
	if family == "" {
		family = map[string]string{"roman": fonts.Serif, "modern": fonts.Mono}[f.family]
	}
	if family == "" {
		family = fonts.Carlito
	}
	name := strings.ToLower(f.name)
	key := fmt.Sprint(family, f.bold, f.italic, name)
	if k := m.faces[key]; k != nil {
		return k
	}
	k := &face{line: 1.2, wide: map[rune]float64{}, real: docxpdf.Widths(name, f.bold, f.italic)}
	if p, err := sfnt.Parse(fonts.Bytes(family, f.bold, f.italic)); err == nil {
		k.font, k.unit = p, float64(p.UnitsPerEm())
		if v, err := p.Metrics(&k.buf, fixed.I(int(k.unit)), xfont.HintingNone); err == nil {
			k.line = float64(v.Height) / 64 / k.unit
		}
	}
	if m.faces == nil {
		m.faces = map[string]*face{}
	}
	m.faces[key] = k
	return k
}

// em gives the width of a character in parts of the size of the font.
func (k *face) em(r rune) float64 {
	if w, ok := k.wide[r]; ok {
		return w
	}
	w := 0.5
	if r >= 0x1100 && (r < 0x1200 || r >= 0x2E80 && r < 0xD7B0 || r >= 0xF900 && r < 0xFB00 || r >= 0xFE30 && r < 0xFF61 || r >= 0x1F000) {
		w = 1 // East Asian
	}
	real, ok := 0.0, false
	if k.real != nil {
		real, ok = k.real(r)
	}
	if ok {
		w = real
	} else if k.font != nil {
		if i, err := k.font.GlyphIndex(&k.buf, r); err == nil && i != 0 {
			if a, err := k.font.GlyphAdvance(&k.buf, i, fixed.I(int(k.unit)), xfont.HintingNone); err == nil {
				w = float64(a) / 64 / k.unit
			}
		}
	}
	k.wide[r] = w
	return w
}

func (f font) shown() float64 { // superscript is written smaller
	if f.raise != "" {
		return f.size * .65
	}
	return f.size
}

func (m *measurer) digit(f font) (w float64) {
	if name := strings.ToLower(f.name); families[name] == "" && f.family != "roman" && f.family != "modern" && docxpdf.Widths(name, f.bold, f.italic) == nil {
		f.name = "Arial" // Carlito, which stands in for it, is narrower than nearly all fonts
	}
	k := m.face(f)
	for r := '0'; r <= '9'; r++ {
		w = max(w, k.em(r))
	}
	return math.Floor(w*f.size*20+.01) / 20 // whole twentieths of a point, as LibreOffice has it
}

// Chars gives the width of a column, in the characters that a workbook counts
// it in, for a width in points. The font is the first of the workbook.
func Chars(points float64, name, family string, size float64) float64 {
	return points / (&measurer{}).digit(font{name: name, family: family, size: size})
}

func (m *measurer) space(f font) float64 { return m.face(f).em(' ') * f.size }

// line gives the height of a line in Excel, which counts whole pixels: 15 points
// for Calibri 11, 12.75 for Arial 10, 15.75 for Times New Roman 12.
func (m *measurer) line(f font) float64 {
	more := 2.2
	if strings.EqualFold(f.name, "Times New Roman") {
		more = 2.9
	}
	return math.Floor(m.face(f).line*f.size*4/3+more) * .75
}

func (m *measurer) width(runs []run, f font) (w float64) {
	for _, r := range runs {
		g := f
		if r.own != nil {
			g = *r.own
		}
		k, size := m.face(g), g.shown()
		for _, c := range r.text {
			if m.room--; m.room < 0 {
				return w
			}
			w += k.em(c) * size
		}
	}
	return w
}

// layOut breaks a text where it says so and, with wrap, where the width ends.
func (m *measurer) layOut(runs []run, f font, width float64, wrap bool) (lines []line) {
	type char struct {
		r   rune
		w   float64
		run int
	}
	var text []char
	for i, r := range runs {
		g := f
		if r.own != nil {
			g = *r.own
		}
		k, size := m.face(g), g.shown()
		for _, c := range r.text {
			if c == '\r' || c == '\n' && !wrap {
				continue
			}
			if m.room--; m.room < 0 || len(text) == maxText {
				break
			}
			text = append(text, char{c, k.em(c) * size, i})
		}
	}
	put := func(part []char) {
		l := line{height: m.line(f)}
		for i := 0; i < len(part); {
			j := i
			var b strings.Builder
			for ; j < len(part) && part[j].run == part[i].run; j++ {
				b.WriteRune(part[j].r)
				l.width += part[j].w
			}
			own := runs[part[i].run].own
			if own != nil {
				l.height = max(l.height, m.line(*own))
			}
			l.runs = append(l.runs, run{b.String(), own})
			i = j
		}
		for i := len(part) - 1; i >= 0 && part[i].r == ' '; i-- {
			l.width -= part[i].w
		}
		lines = append(lines, l)
	}
	from, good, x := 0, 0, 0.0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c.r == '\n' {
			put(text[from:i])
			from, good, x = i+1, i+1, 0
			continue
		}
		if wrap && x+c.w > width && c.r != ' ' && i > from {
			if good == from { // a word wider than the cell
				good = i
			}
			put(text[from:good])
			from, i, x = good, good-1, 0
			continue
		}
		x += c.w
		if c.r == ' ' || c.r == '-' || c.r >= 0x2E80 {
			good = i + 1
		} else if i+1 < len(text) && text[i+1].r >= 0x2E80 {
			good = i + 1
		}
	}
	put(text[from:])
	return lines
}

// clip keeps the letters of a line whose middle stands from from to to, both
// counted from its start. It also gives where the first of them stood.
func (m *measurer) clip(l line, f font, from, to float64) (out line, skipped float64) {
	out.height = l.height
	x := 0.0
	for _, r := range l.runs {
		g := f
		if r.own != nil {
			g = *r.own
		}
		k, size := m.face(g), g.shown()
		var kept strings.Builder
		for _, c := range r.text {
			if m.room--; m.room < 0 {
				break
			}
			w := k.em(c) * size
			switch mid := x + w/2; {
			case mid < from:
				skipped += w
			case mid <= to:
				kept.WriteRune(c)
				out.width += w
			}
			x += w
		}
		if kept.Len() > 0 {
			out.runs = append(out.runs, run{kept.String(), r.own})
		}
	}
	return out, skipped
}

// filled repeats a text as often as it fits in a width.
func (m *measurer) filled(runs []run, f font, width float64) []run {
	wide, letters := m.width(runs, f), len(textOf(runs))
	if wide <= 0 || letters == 0 {
		return runs
	}
	n := int(min(width/wide, float64(1000/letters)))
	out := slices.Clone(runs)
	for i := 1; i < n; i++ {
		out = append(out, runs...)
	}
	return out
}

// spread widens the spaces of a line until it takes up the width.
func (m *measurer) spread(l *line, f font, width float64) {
	spaces := 0
	for _, r := range l.runs {
		spaces += strings.Count(r.text, " ")
	}
	one := m.space(f)
	if spaces == 0 || one <= 0 || width <= l.width {
		return
	}
	more := int(min((width-l.width)/one, 1000))
	l.width += float64(more) * one
	l.runs = slices.Clone(l.runs)
	at := 0
	for i, r := range l.runs {
		var b strings.Builder
		for _, c := range r.text {
			b.WriteRune(c)
			if c == ' ' { // the spaces take the extra ones in turn, evenly
				b.WriteString(strings.Repeat(" ", more*(at+1)/spaces-more*at/spaces))
				at++
			}
		}
		l.runs[i].text = b.String()
	}
}

// far is wider than any page, in twentieths of a point: with it as a negative
// indent, text that is a hair too wide does not go to another line.
const far = 31000

// paragraph writes lines that are already broken. h is left, right or center;
// indent moves the text of the first two.
func paragraph(lines []line, f font, scale float64, h string, indent float64) string {
	left, right := 0, 0
	switch h {
	case "right":
		left, right = -far, tw(indent*scale)
	case "center":
		left, right = -far, -far
	default:
		h, left, right = "left", tw(indent*scale), -far
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<w:p><w:pPr>%s<w:ind w:left="%d" w:right="%d"/><w:jc w:val="%s"/></w:pPr>`, spacing(lines, scale), left, right, h)
	writeLines(&b, lines, f, scale)
	b.WriteString(`</w:p>`)
	return b.String()
}

// spacing keeps lines as high as they were measured, also where a letter comes
// from a font that is higher.
func spacing(lines []line, scale float64) string {
	h := 0.0
	for _, l := range lines {
		h = max(h, l.height)
	}
	return fmt.Sprintf(`<w:spacing w:before="0" w:after="0" w:line="%d" w:lineRule="exact"/>`, tw(h*scale))
}

func writeLines(b *strings.Builder, lines []line, f font, scale float64) {
	for i, l := range lines {
		if i > 0 {
			b.WriteString(`<w:r><w:br/></w:r>`)
		}
		for _, r := range l.runs {
			g := f
			if r.own != nil {
				g = *r.own
			}
			b.WriteString(`<w:r>` + g.xml(scale) + `<w:t xml:space="preserve">` + ooxml.Escape(r.text) + `</w:t></w:r>`)
		}
	}
}

func (f font) xml(scale float64) string {
	var b strings.Builder
	name := ooxml.Escape(f.name)
	b.WriteString(`<w:rPr><w:rFonts w:ascii="` + name + `" w:hAnsi="` + name + `" w:eastAsia="` + name + `" w:cs="` + name + `"/>`)
	if f.bold {
		b.WriteString(`<w:b/>`)
	}
	if f.italic {
		b.WriteString(`<w:i/>`)
	}
	if f.strike {
		b.WriteString(`<w:strike/>`)
	}
	if f.color != "" {
		b.WriteString(`<w:color w:val="` + f.color + `"/>`)
	}
	fmt.Fprintf(&b, `<w:sz w:val="%.2f"/>`, max(2, f.size*scale*2))
	if f.underline != "" {
		b.WriteString(`<w:u w:val="` + f.underline + `"/>`)
	}
	if f.raise != "" {
		b.WriteString(`<w:vertAlign w:val="` + f.raise + `"/>`)
	}
	return b.String() + `</w:rPr>`
}

// tw gives points as twentieths, emu as the unit of drawings.
func tw(pt float64) int    { return int(limit(pt)*20+1000.5) - 1000 }
func emu(pt float64) int64 { return int64(limit(pt) * 12700) }

func limit(pt float64) float64 { return max(-50, min(100_000, pt)) }
