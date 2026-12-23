package odppptx

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// The bounds of a hostile table: a real one has a few dozen cells per side.
const (
	maxRows  = 512
	maxCols  = 64
	maxCells = 4096
)

// table writes the cells of a table as one a:tbl, with a cell for each place of
// the grid that a merge leaves.
func (p *page) table(tbl *nd, pl place) error {
	if pl.w <= 0 || pl.h <= 0 {
		return nil
	}
	rows := p.rows(tbl)
	if len(rows) == 0 {
		return nil
	}
	cols := p.columns(tbl, rows, pl)
	if len(cols) < 1 {
		return nil
	}
	heights := make([]int64, len(rows))
	for i, r := range rows {
		heights[i] = clampN(int64(emuOf(r.a("svg:height"), 0)), 0, 1<<28)
		if heights[i] == 0 {
			heights[i] = clampN(int64(rowHeight(r, p.d)), 0, 1<<28)
		}
	}
	total := int64(0)
	for _, h := range heights {
		total += h
	}
	if total <= 0 {
		for i := range heights {
			heights[i] = max(1, pl.h/int64(len(rows)))
		}
	}
	var b strings.Builder
	id := p.s.id()
	b.WriteString(`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="` + num(int64(id)) +
		`" name="Table ` + num(int64(id)) + `"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>` +
		`<p:xfrm><a:off x="` + num(pl.x) + `" y="` + num(pl.y) + `"/><a:ext cx="` + num(max(1, pl.w)) +
		`" cy="` + num(max(1, pl.h)) + `"/></p:xfrm><a:graphic><a:graphicData uri="` +
		`http://schemas.openxmlformats.org/drawingml/2006/table"><a:tbl>` +
		`<a:tblPr firstRow="0" bandRow="0"><a:tableStyleId>{00000000-0000-0000-0000-000000000000}` +
		`</a:tableStyleId></a:tblPr><a:tblGrid>`)
	for _, w := range cols {
		b.WriteString(`<a:gridCol w="` + num(max(1, w)) + `"/>`)
	}
	b.WriteString(`</a:tblGrid>`)

	used := make([][]bool, len(rows))
	for i := range used {
		used[i] = make([]bool, len(cols))
	}
	cells := 0
	for r, row := range rows {
		b.WriteString(`<a:tr h="` + num(max(1, heights[r])) + `">`)
		col := 0
		for _, tc := range row.kids {
			if tc.name != "table-cell" {
				continue
			}
			for col < len(cols) && used[r][col] {
				col++
			}
			if col >= len(cols) {
				break
			}
			if cells++; cells > maxCells {
				return ooxml.ErrTooBig
			}
			span := int(clampN(tc.Int("table:number-columns-spanned", 1), 1, int64(len(cols)-col)))
			down := int(clampN(tc.Int("table:number-rows-spanned", 1), 1, int64(len(rows)-r)))
			for i := r; i < r+down; i++ {
				for j := col; j < col+span; j++ {
					if used[i][j] {
						down, span = i-r, max(1, j-col)
					}
				}
			}
			for i := r; i < r+down; i++ {
				for j := col; j < col+span; j++ {
					used[i][j] = true
				}
			}
			w, h := int64(0), int64(0)
			for j := col; j < col+span && j < len(cols); j++ {
				w += cols[j]
			}
			for i := r; i < r+down && i < len(rows); i++ {
				h += max(1, heights[i])
			}
			p.cell(&b, tc, row, w, h)
			col += span
		}
		b.WriteString(`</a:tr>`)
	}
	b.WriteString(`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`)
	p.s.covers(pl)
	p.s.body.WriteString(b.String())
	return nil
}

// rows gives the rows of a table with the repeats of the file written out.
func (p *page) rows(tbl *nd) []*nd {
	var out []*nd
	for _, r := range tbl.all("table-row") {
		n := int(clampN(r.Int("table:number-rows-repeated", 1), 1, maxRows))
		if len(out)+n > maxRows {
			return nil
		}
		for range n {
			out = append(out, r)
		}
	}
	return out
}

// columns gives the width of each column of a table.
func (p *page) columns(tbl *nd, rows []*nd, pl place) []int64 {
	var out []int64
	for _, c := range tbl.all("table-column") {
		n := int(clampN(c.Int("table:number-columns-repeated", 1), 1, maxCols))
		if len(out)+n > maxCols {
			return nil
		}
		w := clampN(int64(emuOf(p.d.chain(c.a("table:style-name")).get("table-column-properties", "style:column-width"), 0)), 1, 1<<28)
		for range n {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		n := 0
		for _, tc := range rows[0].kids {
			if tc.name == "table-cell" || tc.name == "covered-table-cell" {
				n += int(clampN(tc.Int("table:number-columns-repeated", 1), 1, maxCols))
			}
		}
		if n == 0 || n > maxCols {
			return nil
		}
		for range n {
			out = append(out, max(1, pl.w/int64(n)))
		}
		return out
	}
	for i, w := range out {
		if w == 0 {
			out[i] = 914400
		}
	}
	return out
}

// rowHeight gives the height that the style of a row asks for.
func rowHeight(r *nd, d *doc) float64 {
	c := d.chain(r.a("table:style-name"))
	return emuOf(c.get("table-row-properties", "style:row-height"), 0)
}

// cell writes one cell of a table: its fill, its lines and its words.
func (p *page) cell(b *strings.Builder, tc, row *nd, w, h int64) {
	name := tc.a("table:style-name")
	if name == "" {
		name = row.a("table:default-cell-style-name")
	}
	c := p.d.chain(name)
	span, down := tc.Int("table:number-columns-spanned", 1), tc.Int("table:number-rows-spanned", 1)
	b.WriteString(`<a:tc`)
	if span > 1 {
		b.WriteString(` gridSpan="` + num(span) + `"`)
	}
	if down > 1 {
		b.WriteString(` rowSpan="` + num(down) + `"`)
	}
	b.WriteString(`>`)
	p.cellText(b, tc, name)
	b.WriteString(`<a:tcPr`)
	for _, a := range [][2]string{{"marL", "fo:padding-left"}, {"marR", "fo:padding-right"},
		{"marT", "fo:padding-top"}, {"marB", "fo:padding-bottom"}} {
		def := int64(25400)
		if a[0] == "marT" || a[0] == "marB" {
			def = 0
		}
		b.WriteString(` ` + a[0] + `="` + num(clampN(emu(c.cellp(a[1]), def), 0, 1<<28)) + `"`)
	}
	switch v := c.cellp("style:vertical-align"); v {
	case "middle":
		b.WriteString(` anchor="ctr"`)
	case "bottom":
		b.WriteString(` anchor="b"`)
	case "":
		if c.cellp("draw:textarea-vertical-align") == "middle" {
			b.WriteString(` anchor="ctr"`)
		} else {
			b.WriteString(` anchor="t"`)
		}
	default:
		b.WriteString(` anchor="t"`)
	}
	b.WriteString(`>`)
	const sides = "LRTB"
	for i := 0; i < 4; i++ {
		if ln, ok := border(c, "fo:border-"+strings.ToLower(sides[i:i+1]), i); ok {
			b.WriteString(ln)
		}
	}
	if rgb, ok := cellFill(c); ok {
		b.WriteString(`<a:solidFill>` + colourXML(rgb, 1) + `</a:solidFill>`)
	}
	b.WriteString(`</a:tcPr></a:tc>`)
}

// cellText writes the words of a cell.
func (p *page) cellText(b *strings.Builder, tc *nd, style string) {
	sc := textCtx{graphic: style}
	var inner strings.Builder
	shown := false
	p.flow(tc, &inner, 0, "", sc, &shown)
	b.WriteString(`<a:txBody><a:bodyPr/><a:lstStyle/>`)
	if shown {
		b.WriteString(inner.String())
	} else {
		b.WriteString(`<a:p><a:endParaRPr/></a:p>`)
	}
	b.WriteString(`</a:txBody>`)
}

// border writes one edge of a cell. A border of the file is a width, a style
// and a colour; the order of the edges is the one of a:tcPr.
func border(c chain, side string, at int) (string, bool) {
	text := c.cellp(side)
	if text == "" {
		text = c.cellp("fo:border")
	}
	fields := strings.Fields(text)
	if len(fields) == 0 || fields[0] == "none" || fields[0] == "hidden" {
		return "", false
	}
	width := clampN(int64(emuOf(fields[0], 0)), 0, 1<<20)
	style, colourAt := "solid", ""
	for _, f := range fields[1:] {
		switch f {
		case "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
			style = f
		default:
			colourAt = f
		}
	}
	if width == 0 {
		return "", false
	}
	rgb := colourOr(colourAt, "000000")
	name := "a:ln" + "LRTB"[at:at+1]
	var b strings.Builder
	b.WriteString(`<` + name + ` w="` + num(width) + `"><a:solidFill>` + colourXML(rgb, 1) + `</a:solidFill>`)
	switch style {
	case "dashed":
		b.WriteString(`<a:prstDash val="dash"/>`)
	case "dotted":
		b.WriteString(`<a:prstDash val="sysDot"/>`)
	case "double":
		b.WriteString(`<a:prstDash val="solid"/>`)
	}
	b.WriteString(`</` + name + `>`)
	return b.String(), true
}

// cellp gives a property of a cell. A file puts the borders of a cell among the
// properties of a paragraph, and its fill and its insets among those of a
// graphic, so all of them are looked at.
func (c chain) cellp(key string) string {
	for _, set := range cellSets {
		if v := c.get(set, key); v != "" {
			return v
		}
	}
	return ""
}

var cellSets = []string{"table-cell-properties", "graphic-properties", "loext:graphic-properties", "paragraph-properties"}

// cellFill gives the colour behind a cell.
func cellFill(c chain) (string, bool) {
	if rgb, ok := colour(c.cellp("fo:background-color")); ok {
		return rgb, true
	}
	if c.cellp("draw:fill") == "solid" {
		if rgb, ok := colour(c.cellp("draw:fill-color")); ok {
			return rgb, true
		}
	}
	return "", false
}
