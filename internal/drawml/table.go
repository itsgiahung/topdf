package drawml

import (
	"encoding/xml"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Tables: a table is drawn as one box for each cell, with its fill, its lines
// and its text, because the renderer puts a floating table anywhere but its
// place. A merged cell is one box that covers the cells it takes.

const (
	maxRows  = 512
	maxCols  = 128
	maxCells = 4096
)

// Files made by other programs often name a table style of PowerPoint without
// its definition. These are Medium Style 2, the style of a new table, in every
// colour of the theme, and the two plain ones.
var builtinStyles = func() map[string]string {
	out := map[string]string{
		"{5940675A-B579-460E-94D1-54222C63F5DA}": tableGridXML,
		"{2D5ABB26-0587-4C30-8999-92F81FD0307C}": `<tblStyle/>`,
	}
	for id, colour := range map[string]string{
		"{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}": "accent1", "{21E4AEA4-8DFA-4A89-87EB-49C32662AFE0}": "accent2",
		"{F5AB1C69-6EDB-4FF4-983F-18BD219EF322}": "accent3", "{00A15C55-8517-42AA-B614-E9B94910E393}": "accent4",
		"{7DF18680-E054-41AD-8BC1-D1AEF772440D}": "accent5", "{93296810-A885-4BE3-A3E7-6D5BEEA58F35}": "accent6",
		"{073A0DAA-6AF3-43AB-8588-CEC1D06C72B9}": "dk1",
	} {
		out[id] = strings.ReplaceAll(mediumStyle2XML, "accent1", colour)
	}
	return out
}()

const (
	whiteLine    = `<ln w="12700"><solidFill><schemeClr val="lt1"/></solidFill></ln>`
	darkLine     = `<ln w="12700"><solidFill><schemeClr val="tx1"/></solidFill></ln>`
	tableGridXML = `<tblStyle><wholeTbl><tcStyle><tcBdr><left>` + darkLine + `</left><right>` + darkLine + `</right><top>` + darkLine +
		`</top><bottom>` + darkLine + `</bottom><insideH>` + darkLine + `</insideH><insideV>` + darkLine + `</insideV></tcBdr></tcStyle></wholeTbl></tblStyle>`
	mediumStyle2XML = `<tblStyle><wholeTbl><tcTxStyle><schemeClr val="dk1"/></tcTxStyle><tcStyle><tcBdr>` +
		`<left>` + whiteLine + `</left><right>` + whiteLine + `</right><top>` + whiteLine + `</top><bottom>` + whiteLine + `</bottom>` +
		`<insideH>` + whiteLine + `</insideH><insideV>` + whiteLine + `</insideV></tcBdr>` +
		`<fill><solidFill><schemeClr val="accent1"><tint val="20000"/></schemeClr></solidFill></fill></tcStyle></wholeTbl>` +
		`<band1H><tcStyle>` + mediumBand + `</tcStyle></band1H><band1V><tcStyle>` + mediumBand + `</tcStyle></band1V>` +
		`<lastCol>` + mediumHead + `</lastCol><firstCol>` + mediumHead + `</firstCol><lastRow>` + mediumHead + `</lastRow><firstRow>` + mediumHead + `</firstRow></tblStyle>`
	mediumBand = `<fill><solidFill><schemeClr val="accent1"><tint val="40000"/></schemeClr></solidFill></fill>`
	mediumHead = `<tcTxStyle b="on"><schemeClr val="lt1"/></tcTxStyle><tcStyle><fill><solidFill><schemeClr val="accent1"/></solidFill></fill></tcStyle>`
)

// table draws the cells of an a:tbl.
func (c *Context) table(tbl *ooxml.Node, box Box) error {
	trs := tbl.All("tr")
	if len(trs) == 0 {
		return nil
	}
	if len(trs) > maxRows {
		return ooxml.ErrTooBig
	}
	pr := tbl.Kid("tblPr")
	cols := tableCols(tbl, trs, box)
	if len(cols) == 0 {
		return nil
	}
	heights := make([]int64, len(trs))
	for i, tr := range trs {
		heights[i] = clampN(intOf(tr, "h", box.H/int64(len(trs))), 0, 1<<28)
		for j, tc := range tr.All("tc") {
			if j < len(cols) && !tc.Bool("hMerge", false) && !tc.Bool("vMerge", false) && tc.Int("rowSpan", 1) <= 1 {
				w := int64(0)
				for k := j; k < len(cols) && int64(k-j) < max(1, tc.Int("gridSpan", 1)); k++ {
					w += cols[k]
				}
				heights[i] = max(heights[i], min(c.cellNeeds(tc, w), 1<<28))
			}
		}
	}
	look := c.tableLook(pr)

	used := make([][]bool, len(trs))
	for i := range used {
		used[i] = make([]bool, len(cols))
	}
	y := box.Y
	cells := 0
	// The text goes over all the fills, so that text that runs over its row is
	// not hidden by the next one.
	var texts []func()
	defer func() {
		for _, draw := range texts {
			draw()
		}
	}()
	for r, tr := range trs {
		col := 0
		tcs := tr.All("tc")
		for j, tc := range tcs {
			// A row has a cell for every column, those that a wide one covers too.
			// Some programs leave the covered ones out.
			if len(tcs) >= len(cols) {
				if col = j; col < len(cols) && used[r][col] {
					continue
				}
			}
			for col < len(cols) && used[r][col] {
				col++
			}
			if col >= len(cols) {
				break
			}
			c.steps++
			if cells++; cells > maxCells {
				return ooxml.ErrTooBig
			}
			hMerge, vMerge := tc.Bool("hMerge", false), tc.Bool("vMerge", false)
			span, down := 1, 1
			if !hMerge {
				span = int(clampN(intOf(tc, "gridSpan", 1), 1, int64(len(cols)-col)))
			}
			if !vMerge {
				down = int(clampN(intOf(tc, "rowSpan", 1), 1, int64(len(trs)-r)))
			}
			x, w, h := box.X, int64(0), int64(0)
			for i := range col {
				x += cols[i]
			}
			for i := col; i < len(cols) && i < col+span; i++ {
				w += cols[i]
			}
			for i := r; i < len(trs) && i < r+down; i++ {
				h += heights[i]
			}
			for i := r; i < len(trs) && i < r+down; i++ {
				for j := col; j < len(cols) && j < col+span; j++ {
					used[i][j] = true
				}
			}
			if !hMerge && !vMerge {
				edge := [4]bool{col == 0, r == 0, col+span >= len(cols), r+down >= len(trs)}
				if text := c.cell(tc, look.parts(r, col, len(trs), len(cols)), edge, Box{x, y, w, h}); text != nil {
					texts = append(texts, text)
				}
			}
			col += span
		}
		y += heights[r]
	}
	return nil
}

// tableCols gives the width of each column of a table.
func tableCols(tbl *ooxml.Node, trs []*ooxml.Node, box Box) []int64 {
	var cols []int64
	for _, g := range tbl.Kid("tblGrid").All("gridCol") {
		if len(cols) == maxCols {
			return nil
		}
		cols = append(cols, clampN(intOf(g, "w", 914400), 1, 1<<28))
	}
	if len(cols) == 0 {
		n := len(trs[0].All("tc"))
		if n == 0 || n > maxCols || box.W <= 0 {
			return nil
		}
		for range n {
			cols = append(cols, max(1, box.W/int64(n)))
		}
	}
	return cols
}

// parts gives what a table style says of a cell, the strongest first.
func (t tableLook) parts(r, col, rows, cols int) (out []*ooxml.Node) {
	add := func(on bool, name string) {
		if p := t.style.Kid(name); on && p != nil {
			out = append(out, p)
		}
	}
	top, bottom := t.on["firstRow"] && r == 0, t.on["lastRow"] && r == rows-1
	left, right := t.on["firstCol"] && col == 0, t.on["lastCol"] && col == cols-1
	add(top && left, "nwCell")
	add(top && right, "neCell")
	add(bottom && left, "swCell")
	add(bottom && right, "seCell")
	add(top, "firstRow")
	add(bottom, "lastRow")
	add(left, "firstCol")
	add(right, "lastCol")
	if t.on["firstRow"] {
		r--
	}
	if t.on["firstCol"] {
		col--
	}
	add(t.on["bandCol"] && !left && !right && col%2 == 0, "band1V")
	add(t.on["bandCol"] && !left && !right && col%2 != 0, "band2V")
	add(t.on["bandRow"] && !top && !bottom && r%2 == 0, "band1H")
	add(t.on["bandRow"] && !top && !bottom && r%2 != 0, "band2H")
	add(true, "wholeTbl")
	return out
}

// tableLook is the style of a table and the parts of it that the table uses.
type tableLook struct {
	style *ooxml.Node
	on    map[string]bool
}

func (c *Context) tableLook(pr *ooxml.Node) tableLook {
	t := tableLook{on: map[string]bool{}}
	for _, name := range []string{"firstRow", "lastRow", "firstCol", "lastCol", "bandRow", "bandCol"} {
		t.on[name] = pr.Bool(name, false)
	}
	id := strings.TrimSpace(textOf(pr.Kid("tableStyleId")))
	for _, s := range c.Tables.All("tblStyle") {
		if s.Attr("styleId") == id && len(s.Kids) > 0 {
			t.style = s
			return t
		}
	}
	if text, ok := builtinStyles[id]; ok {
		t.style = readTree(text)
	}
	return t
}

// readTree reads a literal element of this file. It is only for the styles that
// are written here.
func readTree(text string) *ooxml.Node {
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = false
	top := &ooxml.Node{}
	open := []*ooxml.Node{top}
	for {
		t, err := d.RawToken()
		if err != nil {
			break
		}
		switch t := t.(type) {
		case xml.StartElement:
			n := &ooxml.Node{Name: t.Name.Local, Attrs: t.Attr}
			at := open[len(open)-1]
			at.Kids = append(at.Kids, n)
			open = append(open, n)
		case xml.EndElement:
			if len(open) > 1 {
				open = open[:len(open)-1]
			}
		case xml.CharData:
			open[len(open)-1].Text += string(t)
		}
	}
	if len(top.Kids) == 0 {
		return top
	}
	return top.Kids[0]
}

// cell draws one cell: its fill and its lines, and gives what draws its text. parts are what the table
// style says of it, edge which of its sides are sides of the table.
func (c *Context) cell(tc *ooxml.Node, parts []*ooxml.Node, edge [4]bool, box Box) func() {
	pr := tc.Kid("tcPr")
	paint, ph := fillOf(pr), ""
	for _, p := range parts {
		if paint != nil {
			break
		}
		if paint = fillOf(p.Kid("tcStyle", "fill")); paint == nil {
			if ref := p.Kid("tcStyle", "fillRef"); ref != nil {
				paint = c.styleEntry("fillStyleLst", ref.Int("idx", 0))
				ph, _, _ = c.Theme.Color(ref, c.Roles, "")
			}
		}
	}
	fill, filled := "", false
	if paint != nil {
		c.size = box
		fill, filled = c.fillXML(paint, ph, nil, 0)
	}

	var edges [4]string
	all := true
	for i, name := range [4]string{"lnL", "lnT", "lnR", "lnB"} {
		ln := pr.Kid(name)
		side := [4]string{"left", "top", "right", "bottom"}[i]
		if !edge[i] {
			side = [4]string{"insideV", "insideH", "insideV", "insideH"}[i]
		}
		for _, p := range parts {
			if fillOf(ln) != nil {
				break
			}
			ln = p.Kid("tcStyle", "tcBdr", side, "ln")
		}
		if fillOf(ln) == nil {
			all = false
			continue
		}
		c.inLine = true
		s, ok := c.fillXML(fillOf(ln), "", nil, 0)
		c.inLine = false
		if ok {
			edges[i] = `<a:ln w="` + num(clampN(intOf(ln, "w", 12700), 0, 1<<20)) + `">` + s + `</a:ln>`
		} else {
			all = false
		}
	}
	same := all && edges[0] != "" && edges[0] == edges[1] && edges[1] == edges[2] && edges[2] == edges[3]

	if filled || same {
		line := `<a:ln><a:noFill/></a:ln>`
		if same {
			line = edges[0]
		}
		c.add(c.anchor(box, cellShape(box, fill, line)), "")
	}
	if !same {
		for i, e := range edges {
			if e == "" {
				continue
			}
			b := edgeBox(box, i)
			c.add(c.anchor(b, cellShape(b, `<a:noFill/>`, e)), "")
		}
	}
	for _, d := range [2][2]string{{"lnTlToBr", ""}, {"lnBlToTr", ` flipV="1"`}} {
		ln := pr.Kid(d[0])
		if f := fillOf(ln); f != nil {
			c.inLine = true
			s, ok := c.fillXML(f, "", nil, 0)
			c.inLine = false
			if ok {
				c.add(c.anchor(box, `<wps:wsp><wps:cNvSpPr/>`+spFrame(d[1], box)+`<a:prstGeom prst="line"><a:avLst/></a:prstGeom><a:noFill/>`+
					`<a:ln w="`+num(clampN(intOf(ln, "w", 12700), 0, 1<<20))+`">`+s+`</a:ln></wps:spPr><wps:bodyPr/></wps:wsp>`), "")
			}
		}
	}
	vert := plainOr(pr.Attr("vert"), "horz")
	c.stacked = strings.HasPrefix(vert, "wordArtVert")
	text, shown := c.cellText(tc, parts)
	c.stacked = false
	if !shown {
		return nil
	}
	b := cellBody(pr)
	if vert == "horz" || strings.HasPrefix(vert, "wordArtVert") {
		return func() { c.spillText(box, "", text, b) }
	}
	// Text on its side keeps to its cell.
	b.attrs = append(b.attrs, [2]string{"vert", vert})
	return func() {
		c.add(c.anchor(box, `<wps:wsp><wps:cNvSpPr/>`+spFrame("", box)+`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/>`+
			`<a:ln><a:noFill/></a:ln></wps:spPr><wps:txbx><w:txbxContent>`+text+`</w:txbxContent></wps:txbx>`+b.xml()+`</wps:wsp>`), "")
	}
}

// edgeBox is the place of one line of a cell, on its border.
func edgeBox(box Box, i int) Box {
	switch i {
	case 0:
		return Box{box.X, box.Y, 0, box.H}
	case 1:
		return Box{box.X, box.Y, box.W, 0}
	case 2:
		return Box{box.X + box.W, box.Y, 0, box.H}
	}
	return Box{box.X, box.Y + box.H, box.W, 0}
}

// cellShape is a shape with a fill and a line, and nothing else.
func cellShape(box Box, fill, line string) string {
	return `<wps:wsp><wps:cNvSpPr/><wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="` + num(max(1, box.W)) +
		`" cy="` + num(max(1, box.H)) + `"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom>` + fill + line +
		`</wps:spPr><wps:bodyPr/></wps:wsp>`
}

// cellBody is the text box of a cell, with its insets and its anchor.
func cellBody(pr *ooxml.Node) body {
	var b body
	for i, a := range [4]string{"marL", "marT", "marR", "marB"} {
		b.ins[i] = inset(pr.Attr(a), i)
	}
	b.attrs = [][2]string{{"anchor", plainOr(pr.Attr("anchor"), "t")}}
	return b
}

// cellNeeds guesses the height of a cell from its text, on the low side: a file
// from PowerPoint has the right heights, one from another program often does not.
//
// shortcut: widths of a usual font, not of the font in use; measure if rows of real files come out wrong
func (c *Context) cellNeeds(tc *ooxml.Node, w int64) int64 {
	if tc.Kid("tcPr").Attr("vert") != "" && tc.Kid("tcPr").Attr("vert") != "horz" {
		return 0
	}
	b := cellBody(tc.Kid("tcPr"))
	room := float64(w-b.ins[0]-b.ins[2]) / 12700
	if room < 1 {
		return 0
	}
	high := 0.0
	tx := tc.Kid("txBody")
	sources := append([]*ooxml.Node{tx.Kid("lstStyle")}, c.Styles...)
	for _, p := range tx.All("p") {
		ch := chain{p.Kid("pPr"), nil}
		ch.lv = levelNodes(sources, int(clampN(ch.pPr.Int("lvl", 0), 0, 8)))
		lines, line, word, most := 1.0, 0.0, 0.0, 0.0
		for _, k := range append(p.Kids, p.Kid("endParaRPr")) {
			if k == nil || k.Name == "endParaRPr" && most > 0 {
				continue
			}
			size := 18.0
			if v := c.look(k.Kid("rPr"), ch).node("sz"); v != nil {
				size = float64(clampN(intOf(v, "sz", 1800), 100, 40000)) / 100
			}
			switch k.Name {
			case "endParaRPr":
				if v := intOf(k, "sz", 0); v > 0 {
					size = float64(v) / 100
				}
				most = size
			case "br":
				lines, line, word = lines+1, 0, 0
			case "r", "fld":
				most = max(most, size)
				for _, r := range textOf(k.Kid("t")) {
					a := advance(r) * size * 0.9
					if r == ' ' || r > 0x2E80 {
						word = 0
					} else {
						word += a
					}
					if line += a; line > room && r != ' ' {
						lines++
						if line = word; line > room || line == 0 {
							line, word = a, a
						}
					}
				}
			}
		}
		if most == 0 {
			most = 18
		}
		high += lines * most * 1.15
		for _, side := range []string{"spcBef", "spcAft"} {
			e := ch.kid(side)
			if pts := e.Kid("spcPts"); pts != nil {
				high += float64(clampN(intOf(pts, "val", 0), 0, 100000)) / 100
			} else if pct := e.Kid("spcPct"); pct != nil {
				high += float64(clampN(intOf(pct, "val", 0), 0, 1000000)) / 100000 * most
			}
		}
	}
	return int64(high*12700) + b.ins[1] + b.ins[3]
}

// advance is about how wide a letter is, in parts of its size.
func advance(r rune) float64 {
	switch {
	case r > 0x2E80:
		return 1
	case strings.ContainsRune("ijlI.,:;'|!()[]{}ftr- ", r):
		return 0.29
	case r >= 'A' && r <= 'Z', r == 'm', r == 'w':
		return 0.65
	}
	return 0.5
}

// cellText gives the text of a cell, with the look that its table style gives.
func (c *Context) cellText(tc *ooxml.Node, parts []*ooxml.Node) (string, bool) {
	tx := tc.Kid("txBody")
	if tx == nil || len(tx.All("p")) == 0 {
		return "", false
	}
	colour, bold, italic := "", "", ""
	for _, s := range parts {
		if ts := s.Kid("tcTxStyle"); ts != nil {
			if bold == "" {
				bold = ts.Attr("b")
			}
			if italic == "" {
				italic = ts.Attr("i")
			}
			if colour == "" {
				for _, k := range ts.Kids { // a:fontRef holds a colour too, which PowerPoint ignores
					if rgb, _, ok := c.Theme.Color(k, c.Roles, ""); ok && k.Name != "fontRef" {
						colour = rgb
						break
					}
				}
			}
		}
	}
	if bold == "" && italic == "" && colour == "" {
		return c.textBody(tx, colour)
	}
	r := &ooxml.Node{Name: "defRPr"}
	for _, f := range [][2]string{{"b", bold}, {"i", italic}} {
		switch f[1] {
		case "on", "1", "true":
			r.Attrs = append(r.Attrs, xml.Attr{Name: xml.Name{Local: f[0]}, Value: "1"})
		case "off", "0", "false":
			r.Attrs = append(r.Attrs, xml.Attr{Name: xml.Name{Local: f[0]}, Value: "0"})
		}
	}
	if colour != "" {
		r.Kids = append(r.Kids, solidColour(colour))
	}
	return c.textUnder(tx, r, colour)
}

// textUnder turns text into paragraphs with r as the default look of every
// level, right after what the text body itself says.
func (c *Context) textUnder(tx, r *ooxml.Node, colour string) (string, bool) {
	style := &ooxml.Node{Name: "lstStyle"}
	for i := 1; i <= 9; i++ {
		style.Kids = append(style.Kids, &ooxml.Node{Name: "lvl" + num(int64(i)) + "pPr", Kids: []*ooxml.Node{r}})
	}
	old := c.Styles
	c.Styles = append([]*ooxml.Node{style}, old...)
	text, shown := c.textBody(tx, colour)
	c.Styles = old
	return text, shown
}
