package xlsxdocx

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// write puts the page into the document. The section has no margins on the
// right and below, so that nothing on it can start a page of its own.
func (p *page) write(total int, last bool) {
	s, b := p.s, p.s.b
	var over, drawn strings.Builder // what lies over the table
	frames := p.draw(&drawn)
	b.doc.Body.WriteString(frames)
	if len(p.rows) > 0 && len(p.cols) > 0 {
		p.table(&over)
	}
	// Drawings lie over the text of the cells: their heights go above those of
	// the boxes of text, in the order that they had.
	over.WriteString(strings.ReplaceAll(drawn.String(), `relativeHeight="`, `relativeHeight="10000`))
	p.headFoot(&over, total)
	w, h := s.size()
	turned := ""
	if s.landscape {
		turned = ` w:orient="landscape"`
	}
	sect := fmt.Sprintf(`<w:sectPr><w:pgSz w:w="%d" w:h="%d"%s/><w:pgMar w:top="%d" w:right="0" w:bottom="0" w:left="%d" w:header="0" w:footer="0" w:gutter="0"/></w:sectPr>`,
		tw(w), tw(h), turned, tw(p.top), tw(p.left))
	b.doc.Body.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/></w:rPr>`)
	if !last {
		b.doc.Body.WriteString(sect)
	}
	b.doc.Body.WriteString(`</w:pPr>` + over.String() + `</w:p>`)
	if last {
		b.doc.Body.WriteString(sect)
	}
}

func (p *page) table(over *strings.Builder) {
	s, out := p.s, &p.s.b.doc.Body
	out.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="` + strconv.Itoa(tw(p.xs[len(p.cols)])) + `" w:type="dxa"/><w:tblInd w:w="0" w:type="dxa"/><w:tblLayout w:type="fixed"/>` +
		`<w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="20" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="20" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for j := range p.cols {
		fmt.Fprintf(out, `<w:gridCol w:w="%d"/>`, tw(p.xs[j+1])-tw(p.xs[j]))
	}
	out.WriteString(`</w:tblGrid>`)
	for i, n := range p.rows {
		if s.b.full() {
			break
		}
		fmt.Fprintf(out, `<w:tr><w:trPr><w:trHeight w:val="%d" w:hRule="exact"/></w:trPr>`, max(1, tw(p.ys[i+1])-tw(p.ys[i])))
		p.row(over, i, n)
		out.WriteString(`</w:tr>`)
	}
	out.WriteString(`</w:tbl>`)
}

func (p *page) row(over *strings.Builder, i, n int) {
	s := p.s
	r := s.rows[n]
	if r == nil {
		r = &row{n: n, style: -1}
		if s.b.work -= len(s.merges); s.b.work > 0 {
			for _, m := range s.merges {
				if n >= m.r0 && n <= m.r1 {
					r.merges = append(r.merges, m)
				}
			}
		}
	}
	merges := r.merges
	for _, sp := range r.spills {
		p.spill(over, i, r, sp)
	}
	blank := -1 // where a stretch of empty cells began
	flush := func(j int) {
		if blank >= 0 {
			p.tc(blank, j, "", "", "", "")
			blank = -1
		}
	}
	for j := 0; j < len(p.cols); j++ {
		c := p.cols[j]
		if n == 0 || c == 0 {
			flush(j)
			p.heading(j, n, c)
			continue
		}
		if k := slices.IndexFunc(merges, func(m rect) bool { return m.has(n, c) }); k >= 0 {
			flush(j)
			z := j + 1
			for z < len(p.cols) && p.cols[z] > c && p.cols[z] <= merges[k].c1 {
				z++
			}
			p.merged(over, i, j, z, merges[k])
			j = z - 1
			continue
		}
		l := s.look(r, n, c)
		edges := p.borders(r, n, c, c, l.border)
		k := r.cell(c)
		covered := slices.ContainsFunc(r.spills, func(sp spill) bool { return sp.at == c })
		if k == nil || k.kind == 0 || covered {
			p.diagonal(over, s.styleOf(r, c), box{p.xs[j], p.ys[i], p.xs[j+1] - p.xs[j], p.ys[i+1] - p.ys[i]})
			if edges == "" && l.fill == "" {
				if s.b.work -= len(s.tables); slices.ContainsFunc(s.tables, func(t table) bool {
					return (c == t.c0 || c == t.c1+1) && n >= t.r0-1 && n <= t.r1+1
				}) {
					flush(j) // or the line of the table is drawn along all of the stretch
				}
				if blank < 0 {
					blank = j
				}
				continue
			}
			flush(j)
			p.tc(j, j+1, edges, l.fill, "", "")
			continue
		}
		flush(j)
		full := box{p.xs[j], p.ys[i], p.xs[j+1] - p.xs[j], p.ys[i+1] - p.ys[i]}
		p.diagonal(over, s.styleOf(r, c), full)
		if l.icons != "" {
			p.icon(over, l, full)
			if l.iconOnly {
				p.tc(j, j+1, edges, l.fill, "", "")
				continue
			}
		}
		if l.bar > 0 && l.barRGB != "" && l.fill == "" {
			over.WriteString(p.shape(box{full.x + 1, full.y + 1, (full.w - 2) * l.bar, full.h - 2}, 0, true, `<a:solidFill><a:srgbClr val="`+l.barRGB+`"/></a:solidFill>`, ""))
		}
		if l.turn != 0 {
			p.turned(over, k, l, full)
			p.tc(j, j+1, edges, l.fill, "", "")
			continue
		}
		body := p.content(k, l, full.w/p.scale, full.h/p.scale, true)
		p.tc(j, j+1, edges, l.fill, l.v, body.paragraph(p.scale))
	}
	flush(len(p.cols))
}

// tc writes the cells of the columns from a up to z as one.
func (p *page) tc(a, z int, borders, fill, v, body string) {
	out := &p.s.b.doc.Body
	p.s.b.cells++
	fmt.Fprintf(out, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, tw(p.xs[z])-tw(p.xs[a]))
	if z-a > 1 {
		fmt.Fprintf(out, `<w:gridSpan w:val="%d"/>`, z-a)
	}
	if borders != "" {
		out.WriteString(`<w:tcBorders>` + borders + `</w:tcBorders>`)
	}
	if fill != "" {
		out.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/>`)
	}
	if body == "" {
		out.WriteString(`</w:tcPr><w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/></w:rPr></w:pPr></w:p></w:tc>`)
		return
	}
	out.WriteString(`<w:vAlign w:val="` + map[string]string{"top": "top", "center": "center", "justify": "top", "distributed": "center"}[v])
	if out.Bytes()[out.Len()-1] == '"' {
		out.WriteString("bottom")
	}
	out.WriteString(`"/></w:tcPr>` + body + `</w:tc>`)
}

func (p *page) heading(j, n, c int) {
	name := ""
	if n > 0 {
		name = strconv.Itoa(n)
	} else if c > 0 {
		name = colName(c)
	}
	f := p.s.b.st.fontAt(0)
	f.color = ""
	p.tc(j, j+1, sides([4]side{{"thin", ""}, {"thin", ""}, {"thin", ""}, {"thin", ""}}), "", "center",
		paragraph(p.s.b.fonts.layOut(plain(name), f, 0, false), f, p.scale, "center", 0))
}

// merged writes the part of a merged range that is in one row of the page.
// Fill and borders are cells; the text of a range of several rows lies over
// them, because its place among exact rows is known here.
func (p *page) merged(over *strings.Builder, i, j, z int, m rect) {
	s, n := p.s, p.rows[i]
	r, top := s.rows[n], s.rows[m.r0]
	l := s.look(top, m.r0, m.c0)
	b := border{l.border[0], {}, s.b.st.borderAt(s.b.st.at(s.styleOf(top, m.c1)).border)[2], {}}
	if n == m.r0 {
		b[1] = l.border[1]
	}
	if n == m.r1 {
		b[3] = s.b.st.borderAt(s.b.st.at(s.styleOf(r, m.c0)).border)[3]
	}
	if n > m.r0 { // the lines at the sides belong to the cells of every row
		b[0] = s.b.st.borderAt(s.b.st.at(s.styleOf(r, m.c0)).border)[0]
		b[2] = s.b.st.borderAt(s.b.st.at(s.styleOf(r, m.c1)).border)[2]
	}
	if r == nil {
		r = &row{n: n, style: -1}
	}
	edges := p.borders(r, n, p.cols[j], p.cols[z-1], b)
	p.tc(j, z, edges, l.fill, "", "")
	if i > 0 && p.rows[i-1] >= m.r0 && p.rows[i-1] < n {
		return // shown with the row above
	}
	last := i + 1
	for last < len(p.rows) && p.rows[last] > n && p.rows[last] <= m.r1 {
		last++
	}
	// where the whole range is, which may begin on an earlier page
	shown := box{p.xs[j], p.ys[i], p.xs[z] - p.xs[j], p.ys[last] - p.ys[i]}
	// shortcut: a diagonal of a range that goes over two pages is drawn over each part.
	p.diagonal(over, s.styleOf(top, m.c0), shown)
	k := top.cell(m.c0)
	if k == nil || k.kind == 0 {
		return
	}
	full := box{shown.x - s.colSpan(m.c0, p.cols[j]-1)*p.scale, shown.y - s.rowSpan(m.r0, n-1)*p.scale, s.colSpan(m.c0, m.c1) * p.scale, s.rowSpan(m.r0, m.r1) * p.scale}
	// Columns of the range among the titles are not next to the others: its
	// text stands, as on the sheet, over those behind them.
	if k := p.headCs; j < k && z > k {
		shown.x, shown.w = p.xs[k], p.xs[z]-p.xs[k]
		full.x = shown.x - s.colSpan(m.c0, p.cols[k]-1)*p.scale
	}
	if l.turn != 0 {
		// shortcut: turned text is not cut at the edge of a page, so it is drawn on the first.
		if p.cols[j] == s.firstSeen(m.c0, m.c1) && n == s.firstRow(m.r0, m.r1) {
			p.turned(over, k, l, full)
		}
		return
	}
	body := p.content(k, l, full.w/p.scale, full.h/p.scale, false)
	body.over(over, p, full, shown)
}

func (s *sheet) firstSeen(a, z int) int {
	for ; a < z && s.width(a) == 0; a++ {
	}
	return a
}

func (s *sheet) firstRow(a, z int) int {
	for ; a < z && s.height(a) == 0; a++ {
	}
	return a
}

// spill writes text that runs over its neighbours: the part on this page.
func (p *page) spill(over *strings.Builder, i int, r *row, sp spill) {
	s := p.s
	a, z := -1, -1
	for j := p.headCs; j < len(p.cols); j++ {
		if c := p.cols[j]; c >= sp.from && c <= sp.to {
			if a < 0 {
				a = j
			}
			z = j + 1
		}
	}
	if a < 0 {
		return
	}
	l := s.look(r, r.n, sp.at)
	from, to := sp.at, sp.at
	if l.h == "centerContinuous" && s.b.st.at(s.styleOf(r, sp.at+1)).h == "centerContinuous" {
		to = sp.to
	}
	// where the cell itself is, which may be off this page
	x := p.xs[a] + (s.colX[from]-s.colX[p.cols[a]])*p.scale
	full := box{x, p.ys[i], s.colSpan(from, to) * p.scale, p.ys[i+1] - p.ys[i]}
	body := p.content(r.cell(sp.at), l, full.w/p.scale, full.h/p.scale, false)
	body.over(over, p, full, box{p.xs[a], full.y, p.xs[z] - p.xs[a], full.h})
}

// lines gives the kinds of border: their name in Word, their width in eighths
// of a point, and which one wins between two cells.
var lines = map[string]struct {
	name       string
	size, rank int
}{
	"hair": {"dotted", 2, 1}, "dotted": {"dotted", 6, 2}, "dashDotDot": {"dotDotDash", 6, 3}, "dashDot": {"dotDash", 6, 4},
	"dashed": {"dashed", 6, 5}, "thin": {"single", 6, 6}, "mediumDashDotDot": {"dotDotDash", 14, 7}, "slantDashDot": {"dotDash", 14, 8},
	"mediumDashDot": {"dotDash", 14, 9}, "mediumDashed": {"dashed", 14, 10}, "medium": {"single", 14, 11}, "double": {"double", 6, 12}, "thick": {"single", 20, 13},
}

func stronger(a, b side) side {
	if lines[b.style].rank > lines[a.style].rank {
		return b
	}
	return a
}

// borders gives the lines around the cells of a row from column a to z: their
// own or those that their neighbours have there, whichever is stronger.
func (p *page) borders(r *row, n, a, z int, own border) string {
	s := p.s
	of := func(r *row, c, i int) side {
		if c < 1 || c > maxCol {
			return side{}
		}
		return s.b.st.borderAt(s.b.st.at(s.styleOf(r, c)).border)[i]
	}
	if !r.merged(a - 1) {
		own[0] = stronger(own[0], of(r, a-1, 2))
	}
	if !r.merged(z + 1) {
		own[2] = stronger(own[2], of(r, z+1, 0))
	}
	// A merged range has a line only where it ends, that of its first cell there.
	meets := func(r *row, i int, ends func(rect) bool) {
		c := a
		if r == nil {
			return
		}
		if k := slices.IndexFunc(r.merges, func(m rect) bool { return a >= m.c0 && a <= m.c1 }); k >= 0 {
			if c = r.merges[k].c0; !ends(r.merges[k]) {
				return
			}
		}
		own[4-i] = stronger(own[4-i], of(r, c, i))
	}
	meets(s.rows[n-1], 3, func(m rect) bool { return m.r1 == n-1 })
	meets(s.rows[n+1], 1, func(m rect) bool { return m.r0 == n+1 })
	if s.grid {
		for i := range own {
			own[i] = stronger(own[i], side{"hair", "808080"})
		}
	}
	return sides(own)
}

func sides(b border) string {
	var out strings.Builder
	for i, name := range [4]string{"left", "top", "right", "bottom"} {
		if l, ok := lines[b[i].style]; ok {
			color := b[i].color
			if color == "" {
				color = "000000"
			}
			fmt.Fprintf(&out, `<w:%s w:val="%s" w:sz="%d" w:space="0" w:color="%s"/>`, name, l.name, l.size, color)
		}
	}
	return out.String()
}

// content is the text of a cell, broken into lines that fit.
type content struct {
	lines  []line
	font   font
	h, v   string
	indent float64
	tab    string // text at the right edge, of a format such as "$* 0.00"
	width  float64
}

// content works out what a cell of a size in points says, before scaling.
func (p *page) content(k *cell, l look, w, h float64, inTable bool) content {
	b := p.s.b
	f, out := l.font, content{font: l.font, h: l.h, v: l.v, width: w}
	if l.indent > 0 {
		out.indent = float64(l.indent) * 3 * b.fonts.space(b.st.fontAt(0))
	}
	room := w - 2*inset - out.indent
	usual, runs := "left", k.runs
	switch k.kind {
	case 'n':
		usual = "right"
		format := b.st.format(l.num, b.d1904)
		fits := func(s string) bool { return b.fonts.width([]run{{text: s}}, f) <= room+1 }
		s, color := format.format(k.num, false, "", fits)
		if color != "" {
			f.color = color
		}
		if left, right, two := strings.Cut(s, "\t"); two {
			if fits(left + right) {
				if s, usual, out.h = left+right, "right", "right"; inTable && left != "" {
					s, out.tab, out.h = left, right, "left"
				}
			} else if tight := strings.TrimSpace(left + right); b.fonts.width([]run{{text: tight}}, f) <= w-2 {
				// Rather a number without the room that its format leaves than none.
				s, usual, out.h, out.indent = tight, "right", "right", 0
			} else {
				s = "###"
			}
		} else if !fits(s) && !l.shrink && !strings.Contains(s, "###") {
			s = "###"
		}
		runs = plain(s)
	case 'b':
		usual, runs = "center", plain(valueOf(k).text())
	case 'e':
		usual = "center"
	case 't':
		if s, color := b.st.format(l.num, b.d1904).format(0, true, "\x00", nil); s != "\x00" { // such as 0;-0;;"Mr "@
			f.color = or(color, f.color)
			before, after, shown := strings.Cut(s, "\x00")
			if runs = slices.Clone(runs); !shown {
				runs = nil
			}
			runs = slices.Concat([]run{{text: before}}, runs, []run{{text: after}})
		}
	}
	if l.h == "" || l.h == "general" {
		if out.h != "left" && out.h != "right" {
			out.h = usual
		}
	}
	align := out.h
	switch out.h {
	case "centerContinuous", "distributed":
		out.h = "center"
	case "fill", "justify":
		out.h = "left"
	}
	if l.shrink && !l.wrap {
		if wide := b.fonts.width(runs, f); wide > room && room > 0 {
			by := max(.1, room/wide)
			f.size *= by
			runs = slices.Clone(runs)
			for i, r := range runs {
				if r.own != nil {
					g := *r.own
					g.size *= by
					runs[i].own = &g
				}
			}
		}
	}
	if align == "fill" {
		runs = b.fonts.filled(runs, f, room)
	}
	if l.stacked {
		runs = plain(strings.Join(strings.Split(textOf(runs), ""), "\n"))
		out.h = "center"
	}
	out.font = f
	if l.wrap || l.stacked {
		out.lines = b.fonts.layOut(runs, f, max(room, 1), true)
	} else {
		out.lines = b.fonts.layOut(runs, f, 0, false)
	}
	if align == "justify" || align == "distributed" {
		for i := range out.lines {
			if align == "distributed" || i < len(out.lines)-1 {
				b.fonts.spread(&out.lines[i], f, room)
			}
		}
	}
	// A text in a cell of the table is cut at its sides; one that runs over is
	// cut where it is drawn.
	if inTable && !l.wrap && !l.stacked && k.kind == 't' {
		for i, line := range out.lines {
			x := 0.0 // of the line from the left edge of the text's room
			switch out.h {
			case "right":
				x = room - line.width
			case "center":
				x = (room - line.width) / 2
			}
			if x < -1 || x+line.width > room+1 {
				from := -x - inset - out.indent
				out.lines[i], _ = b.fonts.clip(line, f, from, from+w)
			}
		}
	}
	// Lines that leave the cell are cut off, and those above count first.
	sum := 0.0
	for i, line := range out.lines {
		if sum += line.height; i > 0 && sum > h+line.height*.3 {
			out.lines = out.lines[:i]
			break
		}
	}
	return out
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (c content) paragraph(scale float64) string {
	if c.tab == "" {
		return paragraph(c.lines, c.font, scale, c.h, c.indent)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<w:p><w:pPr><w:tabs><w:tab w:val="right" w:pos="%d"/></w:tabs>%s</w:pPr>`, tw((c.width-2*inset)*scale), spacing(c.lines, scale))
	writeLines(&b, c.lines, c.font, scale)
	b.WriteString(`<w:r><w:tab/></w:r>`)
	writeLines(&b, []line{{runs: plain(c.tab)}}, c.font, scale)
	return b.String() + `</w:p>`
}

// box is a place on the page in points, from the corner of the table.
type box struct{ x, y, w, h float64 }

// over puts the content over the table: placed in full, seen in shown only.
func (c content) over(out *strings.Builder, p *page, full, shown box) {
	high := heightOf(c.lines) * p.scale
	y := full.y + full.h - high
	switch c.v {
	case "top", "justify":
		y = full.y
	case "center", "distributed":
		y = full.y + (full.h-high)/2
	}
	if y < full.y {
		y = full.y
	}
	for _, l := range c.lines { // each on its own, as each has its own place
		h := l.height * p.scale
		wide := l.width * p.scale
		x, left, right := full.x+(inset+c.indent)*p.scale, 0.0, -far/20.0
		left = x - shown.x
		switch c.h { // from the side it hangs on, should the font be another than the one measured
		case "center":
			x = full.x + (full.w-wide)/2
			off := full.x + full.w/2 - shown.x - shown.w/2
			left, right = off-far/20, -off-far/20
		case "right":
			x = full.x + full.w - (l.width+inset+c.indent)*p.scale
			left, right = -far/20, shown.x+shown.w-x-wide
		}
		// A line at the edge of two pages belongs to the one with its middle.
		cut := shown.h < full.h-1 && (y+h/2 < shown.y || y+h/2 >= shown.y+shown.h)
		if !cut && x < shown.x+shown.w && x+wide > shown.x {
			align := c.h
			// Excel cuts what leaves the cells: the letters that are out go.
			if x < shown.x-1 || x+wide > shown.x+shown.w+1 {
				part, skipped := p.s.b.fonts.clip(l, c.font, (shown.x-x)/p.scale, (shown.x+shown.w-x)/p.scale)
				if len(part.runs) == 0 {
					y += h
					continue
				}
				l, x = part, x+skipped*p.scale
				wide = l.width * p.scale
				left, right = x-shown.x, -far/20
				align = "left"
			}
			var b strings.Builder
			fmt.Fprintf(&b, `<w:p><w:pPr>%s<w:ind w:left="%.0f" w:right="%.0f"/><w:jc w:val="%s"/></w:pPr>`, spacing([]line{l}, p.scale), left*20, right*20, or(align, "left"))
			writeLines(&b, []line{l}, c.font, p.scale)
			out.WriteString(p.shape(box{shown.x, y, shown.w, h}, 0, false, `<a:noFill/>`, b.String()+`</w:p>`))
		}
		y += h
	}
}

// turned writes text at an angle.
func (p *page) turned(out *strings.Builder, k *cell, l look, full box) {
	sin, cos := math.Sincos(l.turn * math.Pi / 180)
	sin, cos = math.Abs(sin), math.Abs(cos)
	flat := l
	flat.h, flat.indent, flat.shrink = "left", 0, false
	c := p.content(k, flat, 1e4, 1e4, false)
	if l.wrap && cos < .01 {
		c = p.content(k, flat, full.h/p.scale, full.w/p.scale, false)
	}
	w := 0.0
	for _, line := range c.lines {
		w = max(w, line.width*p.scale)
	}
	w, h := w+2, heightOf(c.lines)*p.scale
	wide, high := w*cos+h*sin, w*sin+h*cos // of the turned text
	x, y := full.x+inset, full.y+full.h-high-inset
	switch l.h {
	case "center", "centerContinuous", "distributed":
		x = full.x + (full.w-wide)/2
	case "right":
		x = full.x + full.w - wide - inset
	}
	switch l.v {
	case "top", "justify":
		y = full.y + inset
	case "center", "distributed":
		y = full.y + (full.h-high)/2
	}
	place := box{x + (wide-w)/2, y + (high-h)/2, w, h}
	out.WriteString(p.shape(place, l.turn, false, `<a:noFill/>`, paragraph(c.lines, c.font, p.scale, "left", 0)))
}

// shape is a box over the table, or behind it, with text or a fill.
func (p *page) shape(at box, turn float64, behind bool, fill, text string) string {
	return p.preset(at, turn, behind, "rect", "", fill, "<a:ln><a:noFill/></a:ln>", text)
}

// preset is a shape of one of the outlines that Office knows by name.
func (p *page) preset(at box, turn float64, behind bool, geom, flip, fill, line, text string) string {
	b := p.s.b
	b.layer++
	id := b.layer
	turned, under := "", 0
	if turn != 0 {
		turned = fmt.Sprintf(` rot="%d"`, int(math.Mod(360-turn, 360)*60000))
	}
	if behind {
		under = 1
	}
	x, y, w, h := emu(p.left+at.x), emu(p.top+at.y), max(1, emu(at.w)), max(1, emu(at.h))
	body := ""
	if text != "" {
		body = `<wps:txbx><w:txbxContent>` + text + `</w:txbxContent></wps:txbx>`
	}
	return fmt.Sprintf(`<w:r><w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="%d" behindDoc="%d" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/>`+
		`<wp:positionH relativeFrom="page"><wp:posOffset>%d</wp:posOffset></wp:positionH><wp:positionV relativeFrom="page"><wp:posOffset>%d</wp:posOffset></wp:positionV>`+
		`<wp:extent cx="%d" cy="%d"/><wp:effectExtent l="0" t="0" r="0" b="0"/><wp:wrapNone/><wp:docPr id="%d" name="Text %d"/><wp:cNvGraphicFramePr/>`+
		`<a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr/><wps:spPr><a:xfrm%s><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm>`+
		`<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s%s</wps:spPr>%s<wps:bodyPr lIns="0" tIns="0" rIns="0" bIns="0" anchor="t"/></wps:wsp></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`,
		id, under, x, y, w, h, id, id, turned+flip, w, h, geom, fill, line, body)
}
