package odsxlsx

import (
	"fmt"
	"strings"
)

// fontRec is how letters look, ready for styles.xml.
type fontRec struct {
	name      string
	size      float64 // points
	bold      bool
	italic    bool
	underline bool
	double    bool
	strike    bool
	color     string // RRGGBB; "" is the default colour
	super     byte   // 0 none, 1 superscript, 2 subscript
	family    byte   // 1 roman, 2 swiss, 3 modern, 0 not known
}

// edge is one side of a border.
type edge struct {
	style  string // an Excel border style: thin, medium, dashed, …
	colour string
}

// props is the look of a cell, after its style chain has been followed.
type props struct {
	font   fontRec
	fill   string  // RRGGBB of the background, "" for none
	border [4]edge // left right top bottom
	align  string  // "" (by value), left, center, right, justify
	valign string  // "" bottom, top, center
	wrap   bool
	shrink bool
	rot    int
	indent int
	num    string // Excel format code, "" for General
	src    string // style:text-align-source
}

// xf is one record of cellXfs.
type xf struct {
	num, font, fill, border int
	align                   alignRec
}

type alignRec struct {
	h, v   string
	wrap   bool
	shrink bool
	indent int
	rot    int
}

// dxf is what a conditional format changes.
type dxfRec struct {
	font fontRec
	fill string
}

// table holds the lists of styles.xml without repeats.
type table struct {
	fonts []fontRec
	fkey  map[string]int
	fills []string
	flkey map[string]int
	bords [][4]edge
	bkey  map[string]int
	codes []string // custom number formats, by id 164 and up
	nkey  map[string]int
	xfs   []xf
	xkey  map[string]int
	dxfs  []dxfRec
	dkey  map[string]int
	base  fontRec // the font of the default cell style
}

func newTable() *table {
	t := &table{
		fkey: map[string]int{}, flkey: map[string]int{}, bkey: map[string]int{},
		nkey: map[string]int{}, xkey: map[string]int{}, dkey: map[string]int{},
	}
	t.fills = []string{"", ""} // 0 none, 1 the grey pattern Excel expects
	t.flkey[""] = 0
	t.bords = [][4]edge{{}, {}}
	t.bkey["0"] = 0
	t.bkey["1"] = 1
	return t
}

func fontKey(f fontRec) string {
	return fmt.Sprintf("%s|%g|%t%t%t%t%t|%s|%d|%d", f.name, f.size, f.bold, f.italic, f.underline, f.double, f.strike, f.color, f.super, f.family)
}

func (t *table) fontID(f fontRec) int {
	k := fontKey(f)
	if id, ok := t.fkey[k]; ok {
		return id
	}
	id := len(t.fonts)
	t.fonts = append(t.fonts, f)
	t.fkey[k] = id
	return id
}

func (t *table) fillID(c string) int {
	if c == "" {
		return 0
	}
	if id, ok := t.flkey[c]; ok {
		return id
	}
	id := len(t.fills)
	t.fills = append(t.fills, c)
	t.flkey[c] = id
	return id
}

func borderKey(b [4]edge) string {
	var s strings.Builder
	for _, e := range b {
		fmt.Fprintf(&s, "%s:%s|", e.style, e.colour)
	}
	return s.String()
}

func (t *table) borderID(b [4]edge) int {
	k := borderKey(b)
	if id, ok := t.bkey[k]; ok {
		return id
	}
	id := len(t.bords)
	t.bords = append(t.bords, b)
	t.bkey[k] = id
	return id
}

// numID registers a custom number format code and gives its id.
func (t *table) numID(code string) int {
	if code == "" || code == "General" {
		return 0
	}
	if id, ok := t.nkey[code]; ok {
		return id
	}
	t.codes = append(t.codes, code)
	id := 163 + len(t.codes)
	t.nkey[code] = id
	return id
}

// xfID registers a cell format and gives its index.
func (t *table) xfID(p *props) int {
	x := xf{num: t.numID(p.num), font: t.fontID(p.font), fill: t.fillID(p.fill), border: t.borderID(p.border)}
	x.align = alignRec{h: p.align, v: p.valign, wrap: p.wrap, shrink: p.shrink, indent: p.indent, rot: p.rot}
	k := fmt.Sprintf("%d|%d|%d|%d|%s|%s|%t%t|%d|%d", x.num, x.font, x.fill, x.border,
		x.align.h, x.align.v, x.align.wrap, x.align.shrink, x.align.indent, x.align.rot)
	if id, ok := t.xkey[k]; ok {
		return id
	}
	id := len(t.xfs)
	t.xfs = append(t.xfs, x)
	t.xkey[k] = id
	return id
}

// dxfID registers a differential format for a conditional format.
func (t *table) dxfID(d dxfRec) int {
	k := fontKey(d.font) + "|" + d.fill
	if id, ok := t.dkey[k]; ok {
		return id
	}
	id := len(t.dxfs)
	t.dxfs = append(t.dxfs, d)
	t.dkey[k] = id
	return id
}

// styleXML writes styles.xml.
func (t *table) styleXML() string {
	var b strings.Builder
	b.WriteString(xmlHead)
	b.WriteString(`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if len(t.codes) > 0 {
		fmt.Fprintf(&b, `<numFmts count="%d">`, len(t.codes))
		for i, code := range t.codes {
			fmt.Fprintf(&b, `<numFmt numFmtId="%d" formatCode="%s"/>`, 164+i, esc(code))
		}
		b.WriteString(`</numFmts>`)
	}
	fmt.Fprintf(&b, `<fonts count="%d">`, len(t.fonts))
	for _, f := range t.fonts {
		b.WriteString(fontXML(f))
	}
	b.WriteString(`</fonts>`)
	fmt.Fprintf(&b, `<fills count="%d">`, len(t.fills))
	b.WriteString(`<fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>`)
	for _, c := range t.fills[2:] {
		fmt.Fprintf(&b, `<fill><patternFill patternType="solid"><fgColor rgb="FF%s"/><bgColor indexed="64"/></patternFill></fill>`, c)
	}
	b.WriteString(`</fills>`)
	fmt.Fprintf(&b, `<borders count="%d"><border><left/><right/><top/><bottom/><diagonal/></border>`, len(t.bords))
	b.WriteString(`<border><left/><right/><top/><bottom/><diagonal/></border>`)
	for _, bd := range t.bords[2:] {
		b.WriteString(`<border>`)
		for i, name := range [4]string{"left", "right", "top", "bottom"} {
			e := bd[i]
			if e.style == "" {
				fmt.Fprintf(&b, `<%s/>`, name)
				continue
			}
			col := e.colour
			if col == "" {
				col = "000000"
			}
			fmt.Fprintf(&b, `<%s style="%s"><color rgb="FF%s"/></%s>`, name, e.style, col, name)
		}
		b.WriteString(`<diagonal/></border>`)
	}
	b.WriteString(`</borders>`)
	b.WriteString(`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`)
	fmt.Fprintf(&b, `<cellXfs count="%d">`, len(t.xfs))
	for _, x := range t.xfs {
		fmt.Fprintf(&b, `<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="%d" xfId="0"`, x.num, x.font, x.fill, x.border)
		if x.num > 0 {
			b.WriteString(` applyNumberFormat="1"`)
		}
		b.WriteString(` applyFont="1" applyFill="1" applyBorder="1"`)
		if x.align != (alignRec{}) {
			b.WriteString(` applyAlignment="1"`)
		}
		b.WriteString(`>`)
		b.WriteString(alignXML(x.align))
		b.WriteString(`</xf>`)
	}
	b.WriteString(`</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>`)
	if len(t.dxfs) > 0 {
		fmt.Fprintf(&b, `<dxfs count="%d">`, len(t.dxfs))
		for _, d := range t.dxfs {
			b.WriteString(`<dxf>`)
			if d.font != (fontRec{}) {
				b.WriteString(fontXML(d.font))
			}
			if d.fill != "" {
				fmt.Fprintf(&b, `<fill><patternFill patternType="solid"><bgColor rgb="FF%s"/></patternFill></fill>`, d.fill)
			}
			b.WriteString(`</dxf>`)
		}
		b.WriteString(`</dxfs>`)
	}
	b.WriteString(`</styleSheet>`)
	return b.String()
}

func alignXML(a alignRec) string {
	if a == (alignRec{}) {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<alignment`)
	if a.h != "" {
		fmt.Fprintf(&b, ` horizontal="%s"`, a.h)
	}
	if a.v != "" {
		fmt.Fprintf(&b, ` vertical="%s"`, a.v)
	}
	if a.rot != 0 {
		fmt.Fprintf(&b, ` textRotation="%d"`, a.rot)
	}
	if a.wrap {
		b.WriteString(` wrapText="1"`)
	}
	if a.shrink {
		b.WriteString(` shrinkToFit="1"`)
	}
	if a.indent > 0 {
		fmt.Fprintf(&b, ` indent="%d"`, a.indent)
	}
	b.WriteString(`/>`)
	return b.String()
}

func fontXML(f fontRec) string {
	var b strings.Builder
	b.WriteString(`<font>`)
	if f.name != "" {
		fmt.Fprintf(&b, `<name val="%s"/>`, esc(f.name))
	}
	if f.family > 0 {
		fmt.Fprintf(&b, `<family val="%d"/>`, f.family)
	}
	if f.size > 0 {
		fmt.Fprintf(&b, `<sz val="%g"/>`, round2(f.size))
	}
	if f.bold {
		b.WriteString(`<b/>`)
	}
	if f.italic {
		b.WriteString(`<i/>`)
	}
	if f.underline {
		if f.double {
			b.WriteString(`<u val="double"/>`)
		} else {
			b.WriteString(`<u val="single"/>`)
		}
	}
	if f.strike {
		b.WriteString(`<strike/>`)
	}
	if f.super == 1 {
		b.WriteString(`<vertAlign val="superscript"/>`)
	} else if f.super == 2 {
		b.WriteString(`<vertAlign val="subscript"/>`)
	}
	if f.color != "" {
		fmt.Fprintf(&b, `<color rgb="FF%s"/>`, f.color)
	}
	b.WriteString(`</font>`)
	return b.String()
}

// borderStyle turns an ODF border side into an Excel one.
func borderStyle(spec string) edge {
	var e edge
	width := 0.0
	for _, f := range strings.Fields(spec) {
		switch {
		case strings.HasPrefix(f, "#"):
			e.colour = colour(f)
		case strings.ContainsAny(f[:1], "0123456789."):
			if v, good := points(f); good {
				width = v
			}
		case f == "none":
			return edge{}
		default:
			e.style = f
		}
	}
	switch e.style {
	case "solid", "":
		e.style = "thin"
		switch {
		case width > 2:
			e.style = "thick"
		case width > 1:
			e.style = "medium"
		}
	case "dashed":
		e.style = "dashed"
	case "dotted":
		e.style = "dotted"
	case "double":
		e.style = "double"
	case "dash-dot":
		e.style = "dashDot"
	case "dash-dot-dot":
		e.style = "dashDotDot"
	default:
		e.style = "thin"
	}
	return e
}
