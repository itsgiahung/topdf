package msxls

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// font is a FONT record of the workbook.
type font struct {
	name      string
	height    int // in twips
	options   int
	colour    int
	weight    int
	escape    int
	underline int
	family    int
	charset   int
}

// xf is an XF record: the look of a cell, by number.
type xf struct {
	font, format     int
	protection       int
	align1, rotation int
	align2           int
	border1, border2 int
	pattern          int
}

// builtinFormats are the number formats every reader knows, from [MS-XLS] 2.4.126.
var builtinFormats = map[int]string{
	0: "General", 1: "0", 2: "0.00", 3: "#,##0", 4: "#,##0.00",
	5: `"$"#,##0_);("$"#,##0)`, 6: `"$"#,##0_);[Red]("$"#,##0)`,
	7: `"$"#,##0.00_);("$"#,##0.00)`, 8: `"$"#,##0.00_);[Red]("$"#,##0.00)`,
	9: "0%", 10: "0.00%", 11: "0.00E+00", 12: "# ?/?", 13: "# ??/??",
	14: "mm-dd-yy", 15: "d-mmm-yy", 16: "d-mmm", 17: "mmm-yy",
	18: "h:mm AM/PM", 19: "h:mm:ss AM/PM", 20: "h:mm", 21: "h:mm:ss",
	22: "m/d/yy h:mm", 37: "#,##0_);(#,##0)", 38: "#,##0_);[Red](#,##0)",
	39: "#,##0.00_);(#,##0.00)", 40: "#,##0.00_);[Red](#,##0.00)",
	41: `_(* #,##0_);_(* \(#,##0\);_(* "-"_);_(@_)`,
	42: `_("$"* #,##0_);_("$"* \(#,##0\);_("$"* "-"_);_(@_)`,
	43: `_(* #,##0.00_);_(* \(#,##0.00\);_(* "-"??_);_(@_)`,
	44: `_("$"* #,##0.00_);_("$"* \(#,##0.00\);_("$"* "-"??_);_(@_)`,
	45: "mm:ss", 46: "[h]:mm:ss", 47: "mmss.0", 48: "##0.0E+0", 49: "@",
}

// builtinNames are the names the file gives by a number, from [MS-XLS] 2.5.114.
var builtinNames = map[int]string{
	0x00: "Consolidate_Area", 0x01: "Auto_Open", 0x02: "Auto_Close",
	0x03: "Extract", 0x04: "Database", 0x05: "Criteria", 0x06: "Print_Area",
	0x07: "Print_Titles", 0x08: "Recorder", 0x09: "Data_Form",
	0x0A: "Auto_Activate", 0x0B: "Auto_Deactivate", 0x0C: "Sheet_Title",
	0x0D: "_FilterDatabase",
}

// firstColours are the colours the first indexes name whatever the palette says.
var firstColours = []uint32{
	0x000000, 0xFFFFFF, 0xFF0000, 0x00FF00, 0x0000FF, 0xFFFF00, 0xFF00FF, 0x00FFFF,
}

// defaultPalette is the one of a file that has none, for the indexes from 8.
var defaultPalette = []uint32{
	0x000000, 0xFFFFFF, 0xFF0000, 0x00FF00, 0x0000FF, 0xFFFF00, 0xFF00FF, 0x00FFFF,
	0x800000, 0x008000, 0x000080, 0x808000, 0x800080, 0x008080, 0xC0C0C0, 0x808080,
	0x9999FF, 0x993366, 0xFFFFCC, 0xCCFFFF, 0x660066, 0xFF8080, 0x0066CC, 0xCCCCFF,
	0x000080, 0xFF00FF, 0xFFFF00, 0x00FFFF, 0x800080, 0x800000, 0x008080, 0x0000FF,
	0x00CCFF, 0xCCFFFF, 0xCCFFCC, 0xFFFF99, 0x99CCFF, 0xFF99CC, 0xCC99FF, 0xFFCC99,
	0x3366FF, 0x33CCCC, 0x99CC00, 0xFFCC00, 0xFF9900, 0xFF6600, 0x666699, 0x969696,
	0x003366, 0x339966, 0x003300, 0x333300, 0x993300, 0x993366, 0x333399, 0x333333,
}

// The styles of a line and of a fill, from [MS-XLS] 2.4.91 and 2.4.150.
var (
	borderStyles = [14]string{"", "thin", "medium", "dashed", "dotted", "thick",
		"double", "hair", "mediumDashed", "dashDot", "mediumDashDot", "dashDotDot",
		"mediumDashDotDot", "slantDashDot"}
	fillPatterns = [19]string{"", "solid", "mediumGray", "darkGray", "lightGray",
		"darkHorizontal", "darkVertical", "darkDown", "darkUp", "darkGrid",
		"darkTrellis", "lightHorizontal", "lightVertical", "lightDown", "lightUp",
		"lightGrid", "lightTrellis", "gray125", "gray0625"}
	horAlign   = [8]string{"", "left", "center", "right", "fill", "justify", "centerContinuous", "distributed"}
	vertAlign  = [5]string{"top", "center", "bottom", "justify", "distributed"}
	underlines = map[int]string{1: "single", 2: "double", 0x21: "singleAccounting", 0x22: "doubleAccounting"}
	sides      = [5]string{"left", "right", "top", "bottom", "diagonal"}
)

func (b *book) readXF(d []byte) {
	if b.biff >= 80 && len(d) >= 20 {
		b.xfs = append(b.xfs, xf{
			font: cfb.U16(d, 0), format: cfb.U16(d, 2), protection: cfb.U16(d, 4),
			align1: cfb.U8(d, 6), rotation: cfb.U8(d, 7), align2: cfb.U8(d, 8),
			border1: cfb.U32(d, 10), border2: cfb.I32(d, 14), pattern: cfb.U16(d, 18),
		})
		return
	}
	if b.biff < 50 || len(d) < 16 {
		return
	}
	// Before BIFF8 the borders and the fill sit in two fields of their own.
	back, fore := cfb.U32(d, 8), cfb.U32(d, 12)
	b.xfs = append(b.xfs, xf{
		font: cfb.U16(d, 0), format: cfb.U16(d, 2), protection: cfb.U16(d, 4),
		align1: cfb.U8(d, 6), rotation: [4]int{0, 255, 90, 180}[cfb.U8(d, 7)&3],
		border1: (back>>22&7)<<12 | (fore&7)<<8 | (fore >> 3 & 7) | (fore>>6&7)<<4 |
			(fore>>16&0x7F)<<16 | (fore>>23&0x7F)<<23,
		border2: (fore >> 9 & 0x7F) | (back>>25&0x7F)<<7 | (back>>16&0x3F)<<26,
		pattern: back&0x7F | (back>>7&0x7F)<<7,
	})
}

// fontXML writes the look of text of a font, or of a stretch of a string.
func (b *book) fontXML(f font, tag string) string {
	var s strings.Builder
	s.WriteString("<" + tag + ">")
	if f.name != "" {
		s.WriteString(`<name val="` + escape(f.name) + `"/>`)
	}
	if f.height != 0 {
		s.WriteString(`<sz val="` + number(f.height, 20) + `"/>`)
	}
	if f.options&1 != 0 || f.weight >= 700 {
		s.WriteString("<b/>")
	}
	if f.options&2 != 0 {
		s.WriteString("<i/>")
	}
	if f.options&8 != 0 {
		s.WriteString("<strike/>")
	}
	if f.options&4 != 0 {
		s.WriteString("<outline/>")
	}
	if f.options&0x10 != 0 {
		s.WriteString("<shadow/>")
	}
	if c := b.colour(f.colour); c != "" {
		s.WriteString(`<color rgb="` + c + `"/>`)
	}
	if u, ok := underlines[f.underline]; ok {
		s.WriteString(`<u val="` + u + `"/>`)
	}
	switch f.escape {
	case 1:
		s.WriteString(`<vertAlign val="superscript"/>`)
	case 2:
		s.WriteString(`<vertAlign val="subscript"/>`)
	}
	if f.family != 0 {
		s.WriteString(`<family val="` + itoa(f.family) + `"/>`)
	}
	if f.charset != 0 {
		s.WriteString(`<charset val="` + itoa(f.charset) + `"/>`)
	}
	s.WriteString("</" + tag + ">")
	return s.String()
}

// stylesXML writes the looks of the workbook: fonts, fills, borders, number
// formats, and the one each cell names.
func (b *book) stylesXML() []byte {
	// A number format that no reader knows by number needs a name here, and so
	// does one that a FORMAT record changed.
	custom := map[string]int{}
	var codes []string
	number := make([]int, len(b.xfs))
	for i, x := range b.xfs {
		code := b.formats[x.format]
		switch {
		case code == "" || code == "General":
		case builtinFormats[x.format] == code:
			number[i] = x.format
		case custom[code] != 0:
			number[i] = custom[code]
		default:
			custom[code] = 164 + len(codes)
			number[i] = custom[code]
			codes = append(codes, code)
		}
	}

	fills := []string{`<fill><patternFill patternType="none"/></fill>`, `<fill><patternFill patternType="gray125"/></fill>`}
	places := map[string]int{fills[0]: 0, fills[1]: 1}
	fillOf := make([]int, len(b.xfs))
	for i, x := range b.xfs {
		name := fillPatterns[min((x.border2>>26)&0x3F, len(fillPatterns)-1)]
		fill := fills[0]
		if name != "" {
			fill = `<fill><patternFill patternType="` + name + `">` + b.painted(x.pattern&0x7F, (x.pattern>>7)&0x7F) + `</patternFill></fill>`
		}
		if _, ok := places[fill]; !ok {
			places[fill] = len(fills)
			fills = append(fills, fill)
		}
		fillOf[i] = places[fill]
	}

	var borders []string
	borderOf := make([]int, len(b.xfs))
	for i, x := range b.xfs {
		border := "<border"
		if x.border1>>30&1 != 0 {
			border += ` diagonalDown="1"`
		}
		if x.border1>>31&1 != 0 {
			border += ` diagonalUp="1"`
		}
		border += ">" +
			b.side(0, x.border1&0xF, x.border1>>16&0x7F) + b.side(1, x.border1>>4&0xF, x.border1>>23&0x7F) +
			b.side(2, x.border1>>8&0xF, x.border2&0x7F) + b.side(3, x.border1>>12&0xF, x.border2>>7&0x7F) +
			b.side(4, x.border2>>21&0xF, x.border2>>14&0x7F) + "</border>"
		if _, ok := places[border]; !ok {
			places[border] = len(borders)
			borders = append(borders, border)
		}
		borderOf[i] = places[border]
	}

	fonts := b.fonts
	if len(fonts) == 0 {
		fonts = []font{{name: "Arial", height: 200, weight: 400}}
	}

	var s strings.Builder
	s.WriteString(header + `<styleSheet xmlns="` + sheetNS + `">`)
	if len(codes) > 0 {
		s.WriteString(`<numFmts count="` + itoa(len(codes)) + `">`)
		for i, code := range codes {
			s.WriteString(`<numFmt numFmtId="` + itoa(164+i) + `" formatCode="` + escape(code) + `"/>`)
		}
		s.WriteString("</numFmts>")
	}
	s.WriteString(`<fonts count="` + itoa(len(fonts)) + `">`)
	for _, f := range fonts {
		s.WriteString(b.fontXML(f, "font"))
	}
	s.WriteString(`</fonts><fills count="` + itoa(len(fills)) + `">` + strings.Join(fills, "") + `</fills>`)
	s.WriteString(`<borders count="` + itoa(len(borders)) + `">` + strings.Join(borders, "") + `</borders>`)
	s.WriteString(`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`)
	s.WriteString(`<cellXfs count="` + itoa(max(len(b.xfs), 1)) + `">`)
	if len(b.xfs) == 0 {
		s.WriteString(`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>`)
	}
	for i, x := range b.xfs {
		fontID := 0
		if x.font > 0 && x.font < len(fonts) {
			fontID = x.font
		}
		s.WriteString(`<xf numFmtId="` + itoa(number[i]) + `" fontId="` + itoa(fontID) +
			`" fillId="` + itoa(fillOf[i]) + `" borderId="` + itoa(borderOf[i]) + `" xfId="0"`)
		if number[i] != 0 {
			s.WriteString(` applyNumberFormat="1"`)
		}
		s.WriteString(` applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1">` + b.look(x) + `</xf>`)
	}
	s.WriteString(`</cellXfs>`)
	s.WriteString(`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>`)
	if len(b.dxfs) > 0 {
		s.WriteString(`<dxfs count="` + itoa(len(b.dxfs)) + `">` + strings.Join(b.dxfs, "") + `</dxfs>`)
	}
	s.WriteString(`<tableStyles count="0" defaultTableStyle="TableStyleMedium2" defaultPivotStyle="PivotStyleLight16"/>`)
	s.WriteString(`</styleSheet>`)
	return []byte(s.String())
}

// painted gives the two colours of a fill.
func (b *book) painted(fore, back int) string {
	out := ""
	if c := b.colour(fore); c != "" {
		out += `<fgColor rgb="` + c + `"/>`
	}
	if c := b.colour(back); c != "" {
		out += `<bgColor rgb="` + c + `"/>`
	}
	return out
}

// side gives one side of a border.
func (b *book) side(tag, style, colour int) string {
	name := sides[tag]
	if style <= 0 || style >= len(borderStyles) {
		return "<" + name + "/>"
	}
	out := "<" + name + ` style="` + borderStyles[style] + `">`
	if c := b.colour(colour); c != "" {
		out += `<color rgb="` + c + `"/>`
	}
	return out + "</" + name + ">"
}

// look gives the alignment and the protection of a cell, when they are not the
// ones of a new cell.
func (b *book) look(x xf) string {
	attrs := ""
	add := func(name, value string) {
		if value != "" {
			attrs += " " + name + `="` + value + `"`
		}
	}
	add("horizontal", horAlign[x.align1&7])
	add("vertical", vertAlign[min(x.align1>>4&7, len(vertAlign)-1)])
	if x.rotation != 0 && (x.rotation <= 180 || x.rotation == 255) {
		add("textRotation", itoa(x.rotation))
	}
	if x.align1&8 != 0 {
		add("wrapText", "1")
	}
	if x.align2&0x10 != 0 {
		add("shrinkToFit", "1")
	}
	if x.align2&0xF != 0 {
		add("indent", itoa(x.align2&0xF))
	}
	if x.align2>>6&3 != 0 {
		add("readingOrder", itoa(x.align2>>6&3))
	}
	out := ""
	if attrs != "" {
		out = "<alignment" + attrs + "/>"
	}
	if x.protection&2 != 0 {
		out += `<protection locked="1" hidden="1"/>`
	} else if x.protection&1 == 0 && attrs != "" {
		out += `<protection locked="0"/>`
	}
	return out
}
