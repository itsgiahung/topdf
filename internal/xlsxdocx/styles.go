package xlsxdocx

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// stdIndexed is the palette of indexed colour numbers, 0 to 63.
var stdIndexed = []string{
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"000000", "FFFFFF", "FF0000", "00FF00", "0000FF", "FFFF00", "FF00FF", "00FFFF",
	"800000", "008000", "000080", "808000", "800080", "008080", "C0C0C0", "808080",
	"9999FF", "993366", "FFFFCC", "CCFFFF", "660066", "FF8080", "0066CC", "CCCCFF",
	"000080", "FF00FF", "FFFF00", "00FFFF", "800080", "800000", "008080", "0000FF",
	"00CCFF", "CCFFFF", "CCFFCC", "FFFF99", "99CCFF", "FF99CC", "CC99FF", "FFCC99",
	"3366FF", "33CCCC", "99CC00", "FFCC00", "FF9900", "FF6600", "666699", "969696",
	"003366", "339966", "003300", "333300", "993300", "993366", "333399", "333333",
}

// indexedColor gives the colour of an index; the file may have its own palette.
func indexedColor(n int, own []string) string {
	if n < 0 || n >= 64 { // 64 and 65 are the colours of the system
		return ""
	}
	if own != nil && n >= 0 && n < len(own) && own[n] != "" {
		return own[n]
	}
	if n >= 0 && n < len(stdIndexed) {
		return stdIndexed[n]
	}
	return ""
}

type font struct {
	name, family string  // family is roman, swiss, modern or "" for a font that may be missing
	size         float64 // points
	bold, italic bool
	strike       bool
	underline    string // as Word calls it
	color        string // RRGGBB, "" for the usual one
	raise        string // superscript, subscript
}

type side struct{ style, color string }

// border has the sides left, top, right, bottom.
type border [4]side

// diagonal is the line across a cell.
type diagonal struct {
	up, down bool
	side
}

// xf is a cell format. font, fill and border are indexes.
type xf struct {
	num, font, fill, border int
	h, v                    string
	wrap, shrink            bool
	indent                  int
	turn                    float64 // degrees against the clock, -90 to 90
	stacked                 bool    // letters one under the other
}

// dxf is what a conditional format changes; nil and "" leave things alone.
type dxf struct {
	fill               string
	border             border
	color, line        string
	bold, italic, thru int // 1 on, -1 off
}

type styles struct {
	saving  bool // a white fill is nothing to see
	codes   map[int]string
	parsed  map[int]*numFmt
	fonts   []font
	fills   []string // RRGGBB, "" for none
	borders []border
	diags   []diagonal // by the number of the border
	xfs     []xf
	dxfs    []dxf
	palette []string
	theme   *ooxml.Theme
}

func readStyles(root *ooxml.Node, theme *ooxml.Theme) *styles {
	st := &styles{codes: map[int]string{}, parsed: map[int]*numFmt{}, theme: theme}
	for _, n := range root.Kid("numFmts").All("numFmt") {
		st.codes[int(n.Int("numFmtId", 0))] = n.Attr("formatCode")
	}
	for _, n := range root.Kid("colors", "indexedColors").All("rgbColor") {
		st.palette = append(st.palette, hexColor(n.Attr("rgb")))
	}
	for _, n := range root.Kid("fonts").All("font") {
		st.fonts = append(st.fonts, st.readFont(n))
	}
	for _, n := range root.Kid("fills").All("fill") {
		st.fills = append(st.fills, st.readFill(n))
	}
	for _, n := range root.Kid("borders").All("border") {
		st.borders = append(st.borders, st.readBorder(n))
		d := diagonal{up: n.Bool("diagonalUp", false), down: n.Bool("diagonalDown", false)}
		if k := n.Kid("diagonal"); (d.up || d.down) && k != nil {
			if _, ok := lines[k.Attr("style")]; ok {
				d.side = side{k.Attr("style"), st.color(k.Kid("color"))}
			}
		}
		st.diags = append(st.diags, d)
	}
	// cellXfs repeat what they take from cellStyleXfs, so those need no look.
	for _, n := range root.Kid("cellXfs").All("xf") {
		x := xf{num: int(n.Int("numFmtId", 0)), font: int(n.Int("fontId", 0)), fill: int(n.Int("fillId", 0)), border: int(n.Int("borderId", 0))}
		a := n.Kid("alignment")
		x.h, x.v = a.Attr("horizontal"), a.Attr("vertical")
		x.wrap, x.shrink = a.Bool("wrapText", false), a.Bool("shrinkToFit", false)
		x.wrap = x.wrap || x.h == "justify" || x.h == "distributed" || x.v == "justify" || x.v == "distributed"
		x.indent = int(max(0, min(250, a.Int("indent", 0))))
		switch t := a.Int("textRotation", 0); {
		case t == 255:
			x.stacked = true
		case t > 90 && t <= 180:
			x.turn = float64(90 - t)
		case t > 0 && t <= 90:
			x.turn = float64(t)
		}
		st.xfs = append(st.xfs, x)
	}
	for _, n := range root.Kid("dxfs").All("dxf") {
		d := dxf{border: st.readBorder(n.Kid("border"))}
		if f := n.Kid("fill"); f != nil {
			d.fill = st.readFill(f)
			if back := st.color(f.Kid("patternFill", "bgColor")); back != "" && f.Kid("patternFill").Attr("patternType") == "solid" {
				d.fill = back // here the back is the colour that shows
			}
		}
		onOff := func(name string) int {
			switch k := n.Kid("font", name); {
			case k == nil:
				return 0
			case k.Bool("val", true):
				return 1
			}
			return -1
		}
		d.bold, d.italic, d.thru = onOff("b"), onOff("i"), onOff("strike")
		d.color = st.color(n.Kid("font", "color"))
		if u := n.Kid("font", "u"); u != nil {
			d.line = underlined(u)
		}
		st.dxfs = append(st.dxfs, d)
	}
	return st
}

// at gives a format by its number, the first for a wrong one.
func (st *styles) at(i int) xf {
	if i < 0 || i >= len(st.xfs) {
		if i = 0; len(st.xfs) == 0 {
			return xf{}
		}
	}
	return st.xfs[i]
}

func (st *styles) fontAt(i int) font {
	if i < 0 || i >= len(st.fonts) {
		if i = 0; len(st.fonts) == 0 {
			return font{name: "Calibri", size: 11}
		}
	}
	return st.fonts[i]
}

func (st *styles) fillAt(i int) string {
	if i < 0 || i >= len(st.fills) {
		return ""
	}
	return st.fills[i]
}

func (st *styles) borderAt(i int) border {
	if i < 0 || i >= len(st.borders) {
		return border{}
	}
	return st.borders[i]
}

func (st *styles) diagonalAt(i int) diagonal {
	if b := st.at(i).border; b >= 0 && b < len(st.diags) {
		return st.diags[b]
	}
	return diagonal{}
}

// marked tells whether Excel prints up to an empty cell of this format.
func (st *styles) marked(i int) bool {
	x := st.at(i)
	fill := st.fillAt(x.fill)
	return fill != "" && !(st.saving && fill == "FFFFFF") || st.borderAt(x.border) != border{} || st.diagonalAt(i).style != ""
}

// code gives a number format as it is written.
func (st *styles) code(i int) string {
	code, ok := st.codes[i]
	if !ok && i >= 0 && i < len(builtIn) {
		code = builtIn[i]
	}
	if code == "" || len(code) > 255 { // Excel allows no longer ones
		code = "General"
	}
	return code
}

func (st *styles) format(i int, d1904 bool) *numFmt {
	if f := st.parsed[i]; f != nil {
		return f
	}
	f := parseNumFmt(st.code(i))
	f.d1904 = d1904
	st.parsed[i] = f
	return f
}

// readFont reads font of the styles, or rPr of a run of text.
func (st *styles) readFont(n *ooxml.Node) font {
	f := font{name: "Calibri", size: 11}
	for _, k := range n.Kids {
		on := k.Bool("val", true)
		switch k.Name {
		case "name", "rFont":
			f.name = k.Val()
		case "family":
			f.family = map[string]string{"1": "roman", "2": "swiss", "3": "modern"}[k.Val()]
		case "sz":
			if v, ok := parseNum(k.Val()); ok && v >= 1 && v <= 409 {
				f.size = v
			}
		case "b":
			f.bold = on
		case "i":
			f.italic = on
		case "strike":
			f.strike = on
		case "u":
			f.underline = underlined(k)
		case "color":
			f.color = st.color(k)
		case "vertAlign":
			if v := k.Val(); v == "superscript" || v == "subscript" {
				f.raise = v
			}
		}
	}
	switch n.Kid("scheme").Val() { // the theme goes before the name
	case "minor":
		f.name = st.theme.Minor
	case "major":
		f.name = st.theme.Major
	}
	return f
}

func underlined(n *ooxml.Node) string {
	switch v := n.Val(); v {
	case "none":
		return ""
	case "double", "doubleAccounting":
		return "double"
	}
	return "single"
}

// patternInk is how much of a pattern's first colour the eye sees.
var patternInk = map[string]float64{
	"solid": 1, "darkGray": .75, "mediumGray": .5, "lightGray": .25,
	"gray125": .125, "gray0625": .0625, "gray": .5,
	"darkHorizontal": .5, "darkVertical": .5, "darkDown": .5, "darkUp": .5,
	"darkGrid": .5, "darkTrellis": .5,
	"lightHorizontal": .25, "lightVertical": .25, "lightDown": .25, "lightUp": .25,
	"lightGrid": .25, "lightTrellis": .25,
}

func (st *styles) readFill(n *ooxml.Node) string {
	if g := n.Kid("gradientFill"); g != nil { // shortcut: its first colour; a cell of Word has no gradient
		return st.color(g.Kid("stop", "color"))
	}
	p := n.Kid("patternFill")
	front, back, kind := st.color(p.Kid("fgColor")), st.color(p.Kid("bgColor")), p.Attr("patternType")
	switch {
	case kind == "none", kind == "" && back == "" && front == "":
		return ""
	case n.Kid("patternFill", "bgColor") != nil && kind == "": // a conditional format names only the back
		return back
	case kind == "solid" || kind == "":
		if front == "" {
			return back
		}
		return front
	}
	if front == "" {
		front = "000000"
	}
	if back == "" {
		back = "FFFFFF"
	}
	return mix(front, back, patternInk[kind])
}

// mix blends two colours: the share of the first is ink.
func mix(a, b string, ink float64) string {
	if ink >= 1 {
		return a
	}
	if ink <= 0 {
		return b
	}
	av, bv := hexRGB(a), hexRGB(b)
	var out [3]byte
	for i := range 3 {
		out[i] = byte(int(float64(av[i])*ink + float64(bv[i])*(1-ink) + .5))
	}
	return hexString(out)
}

func hexRGB(s string) [3]byte {
	var out [3]byte
	for i := range 3 {
		if len(s) > i*2+1 {
			v := 0
			for _, c := range s[i*2 : i*2+2] {
				v *= 16
				switch {
				case c >= '0' && c <= '9':
					v += int(c - '0')
				case c >= 'a' && c <= 'f':
					v += int(c-'a') + 10
				case c >= 'A' && c <= 'F':
					v += int(c-'A') + 10
				}
			}
			out[i] = byte(v)
		}
	}
	return out
}

func hexString(rgb [3]byte) string {
	const digits = "0123456789ABCDEF"
	out := make([]byte, 6)
	for i, v := range rgb {
		out[i*2] = digits[v>>4]
		out[i*2+1] = digits[v&15]
	}
	return string(out)
}

func (st *styles) readBorder(n *ooxml.Node) (b border) {
	for i, names := range [4][2]string{{"left", "start"}, {"top"}, {"right", "end"}, {"bottom"}} {
		k := n.Kid(names[0])
		if k == nil && names[1] != "" {
			k = n.Kid(names[1])
		}
		if _, ok := lines[k.Attr("style")]; ok {
			b[i] = side{k.Attr("style"), st.color(k.Kid("color"))}
		}
	}
	return b
}

// color gives RRGGBB, or "" for none and for the automatic one.
func (st *styles) color(n *ooxml.Node) string {
	rgb := ""
	switch {
	case n == nil:
		return ""
	case n.Attr("rgb") != "":
		rgb = hexColor(n.Attr("rgb"))
	case n.Attr("theme") != "":
		names := [12]string{"lt1", "dk1", "lt2", "dk2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6", "hlink", "folHlink"}
		if i := n.Int("theme", -1); i >= 0 && int(i) < len(names) {
			rgb = st.theme.Colors[names[i]]
		}
	case n.Attr("indexed") != "":
		rgb = indexedColor(int(n.Int("indexed", 64)), st.palette)
	}
	if by, ok := parseNum(n.Attr("tint")); ok && by != 0 && rgb != "" {
		rgb = ooxml.Tint(rgb, max(-1, min(1, by)))
	}
	return rgb
}

// hexColor takes AARRGGBB or RRGGBB, and gives "" for anything else.
func hexColor(s string) string {
	if len(s) == 8 {
		s = s[2:]
	}
	if s = strings.ToUpper(s); len(s) != 6 || strings.Trim(s, "0123456789ABCDEF") != "" {
		return ""
	}
	return s
}
