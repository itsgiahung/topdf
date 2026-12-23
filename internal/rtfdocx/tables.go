package rtfdocx

import (
	"slices"
	"strconv"
	"strings"
)

const (
	maxRows  = 20000 // in one table
	maxCells = 128   // in one row
	maxNest  = 9     // tables inside tables
)

// In a file the text of the cells comes first or after the description of the row
// (\trowd to \cellx), or the description comes twice, or only for the first row.
// So the cells are gathered on their own, and \row joins them to the last
// description at their depth.

// table is a table whose end has been read.
type table struct{ rows []*row }

// level is a table that is still open.
type level struct {
	table
	cells [][]any // of the row that is being read
	cell  []any   // the open cell
}

// row is the description of a row, and its cells once it has ended.
type row struct {
	cells  []*tcell
	text   [][]any
	left   int
	height int
	align  string
	pad    [4]int    // left, top, right, bottom, of cells that do not say
	brd    [6]border // top, left, bottom, right, between rows, between columns
	exact  bool
	header bool
	keep   bool
}

type tcell struct {
	right  int
	mergeH byte // 0 none, 1 starts a merge, 2 continues one
	mergeV byte
	vAlign string
	shade  string
	brd    [4]border // top, left, bottom, right
	pad    [4]int    // left, top, right, bottom
}

// depth tells in how many tables a paragraph is.
func (c *conv) depth(pa pap) int {
	switch {
	case pa.itap > 0:
		return min(pa.itap, maxNest-1)
	case pa.inTable, c.open:
		return 1
	}
	return 0
}

// settle opens and closes tables until n are open. A closed one is part of the
// open cell around it.
func (c *conv) settle(n int) {
	for len(c.levels) > n {
		last := c.levels[len(c.levels)-1]
		c.levels = c.levels[:len(c.levels)-1]
		if len(last.cell) > 0 {
			last.cells = append(last.cells, last.cell)
		}
		if len(last.cells) > 0 { // a row without its end
			c.addRow(last, len(c.levels)+1)
		}
		if len(last.rows) > 0 {
			c.add(&last.table)
		}
	}
	for len(c.levels) < n {
		c.levels = append(c.levels, &level{})
	}
}

// add puts a block in the innermost open cell, or in the document.
func (c *conv) add(bl any) {
	if n := len(c.levels); n > 0 {
		c.levels[n-1].cell = append(c.levels[n-1].cell, bl)
		return
	}
	c.blocks = append(c.blocks, bl)
}

func (c *conv) emit(bl any, depth int) {
	c.settle(depth)
	c.add(bl)
}

func (c *conv) rowDef() {
	c.row = &row{}
	c.pend = &tcell{}
	depth := max(1, min(c.st.pap.itap, maxNest-1))
	c.defs[depth] = c.row
	c.open = c.open || depth == 1
}

// pendCell is the cell whose properties are being read, before its \cellx.
func (c *conv) pendCell() *tcell {
	if c.pend == nil {
		c.pend = &tcell{}
	}
	return c.pend
}

func (c *conv) cellx(t token) {
	if c.row == nil || len(c.row.cells) >= maxCells {
		return
	}
	cl := c.pendCell()
	cl.right = max(-31680, min(100000, t.n))
	c.row.cells = append(c.row.cells, cl)
	c.pend = &tcell{}
}

func (c *conv) cellEnd(depth int) {
	depth = min(depth, maxNest-1)
	c.closeRun()
	p := c.paraNow()
	p.pap, p.mark = c.st.pap, c.st.chp
	c.para = nil
	c.emit(p, depth)
	l := c.levels[depth-1]
	l.cells = append(l.cells, l.cell)
	l.cell = nil
}

func (c *conv) rowEnd(depth int) {
	depth = min(depth, maxNest-1)
	c.flushPara()
	if depth == 1 {
		c.open = false
	}
	if len(c.levels) < depth {
		return
	}
	c.settle(depth)
	l := c.levels[depth-1]
	if len(l.cell) > 0 { // what came after the last \cell belongs to the row, as at the end of the file
		l.cells = append(l.cells, l.cell)
		l.cell = nil
	}
	c.addRow(l, depth)
}

// addRow joins the cells that were read to the description of their row.
func (c *conv) addRow(l *level, depth int) {
	cells := l.cells
	l.cells, l.cell = nil, nil
	if len(cells) == 0 || len(l.rows) >= maxRows {
		return
	}
	r := row{}
	if def := c.defs[depth]; def != nil {
		r = *def
	}
	if len(r.cells) == 0 { // never described: cells of an inch and a half
		for i := range min(len(cells), maxCells) {
			r.cells = append(r.cells, &tcell{right: (i + 1) * 2160})
		}
	}
	if n := len(r.cells); len(cells) > n { // more cells than the row has: keep their text
		for _, extra := range cells[n:] {
			cells[n-1] = append(cells[n-1], extra...)
		}
		cells = cells[:n]
	}
	r.text = cells
	l.rows = append(l.rows, &r)
}

// edges gives where the cells of a row end; each has some width.
func (r *row) edges() []int {
	out := make([]int, len(r.cells))
	at := r.left
	for i, cl := range r.cells {
		at = max(cl.right, at+40)
		out[i] = at
	}
	return out
}

func (c *conv) writeTable(b *strings.Builder, t *table) {
	// The grid has a line wherever a cell of any row ends.
	const near = 20
	var grid []int
	line := func(x int) (int, bool) {
		i, _ := slices.BinarySearch(grid, x-near)
		return i, i < len(grid) && grid[i] <= x+near
	}
	for _, r := range t.rows {
		for _, x := range append(r.edges(), r.left) {
			if i, ok := line(x); !ok && len(grid) < 4*maxCells {
				grid = slices.Insert(grid, i, x)
			}
		}
	}
	at := func(x int) int { i, _ := line(x); return min(i, len(grid)-1) }

	first := t.rows[0]
	b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="` + strconv.Itoa(grid[len(grid)-1]-grid[0]) + `" w:type="dxa"/>`)
	if first.align != "" {
		b.WriteString(`<w:jc w:val="` + first.align + `"/>`)
	} else {
		b.WriteString(`<w:tblInd w:w="` + strconv.Itoa(grid[0]) + `" w:type="dxa"/>`)
	}
	b.WriteString(`<w:tblLayout w:type="fixed"/>` + padding("tblCellMar", first.pad) + `</w:tblPr><w:tblGrid>`)
	for i := 1; i < len(grid); i++ {
		b.WriteString(`<w:gridCol w:w="` + strconv.Itoa(grid[i]-grid[i-1]) + `"/>`)
	}
	b.WriteString("</w:tblGrid>")
	for i, r := range t.rows {
		if b.Len() > maxText {
			break // writeBlocks reports it
		}
		c.writeRow(b, r, at, i == 0, i == len(t.rows)-1, first.pad)
	}
	b.WriteString("</w:tbl>")
}

func (c *conv) writeRow(b *strings.Builder, r *row, at func(int) int, top, bottom bool, pad [4]int) {
	b.WriteString("<w:tr><w:trPr>")
	if before := at(r.left); before > 0 {
		b.WriteString(`<w:gridBefore w:val="` + strconv.Itoa(before) + `"/>`)
	}
	if r.keep {
		b.WriteString("<w:cantSplit/>")
	}
	if r.header {
		b.WriteString("<w:tblHeader/>")
	}
	if r.exact {
		b.WriteString(`<w:trHeight w:val="` + strconv.Itoa(-r.height) + `" w:hRule="exact"/>`)
	} else if r.height > 0 {
		b.WriteString(`<w:trHeight w:val="` + strconv.Itoa(r.height) + `" w:hRule="atLeast"/>`)
	}
	b.WriteString("</w:trPr>")
	edges := r.edges()
	prev := r.left
	for i := 0; i < len(r.cells); i++ {
		cl, from := r.cells[i], i
		// A cell that starts a merge covers the ones after it that join in.
		for cl.mergeH == 1 && i+1 < len(r.cells) && r.cells[i+1].mergeH == 2 {
			i++
		}
		right := edges[i]
		span := at(right) - at(prev)
		if span <= 0 {
			continue
		}
		b.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + strconv.Itoa(right-prev) + `" w:type="dxa"/>`)
		if span > 1 {
			b.WriteString(`<w:gridSpan w:val="` + strconv.Itoa(span) + `"/>`)
		}
		switch cl.mergeV {
		case 1:
			b.WriteString(`<w:vMerge w:val="restart"/>`)
		case 2:
			b.WriteString("<w:vMerge/>")
		}
		// The lines of the row stand in for those that a cell does not name.
		brd := cl.brd
		for side, own := range brd {
			from := side
			switch {
			case side == 0 && !top, side == 2 && !bottom:
				from = 4
			case side == 1 && from > 0 && prev != r.left, side == 3 && i < len(r.cells)-1:
				from = 5
			}
			if own.kind == "" {
				brd[side] = r.brd[from]
			}
		}
		b.WriteString(borders("tcBorders", brd))
		if cl.shade != "" {
			b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + cl.shade + `"/>`)
		}
		if cl.vAlign == "center" || cl.vAlign == "bottom" {
			b.WriteString(`<w:vAlign w:val="` + cl.vAlign + `"/>`)
		}
		own := cl.pad
		for k, v := range own {
			if v == 0 {
				own[k] = r.pad[k]
			}
		}
		if own != pad {
			b.WriteString(padding("tcMar", own))
		}
		b.WriteString("</w:tcPr>")
		var text []any
		if from < len(r.text) {
			text = r.text[from]
		}
		c.writeBlocks(b, text)
		// A cell must end in a paragraph.
		if len(text) == 0 {
			b.WriteString("<w:p/>")
		} else if _, ok := text[len(text)-1].(*table); ok {
			b.WriteString("<w:p/>")
		}
		b.WriteString("</w:tc>")
		prev = right
	}
	b.WriteString("</w:tr>")
}

func padding(name string, pad [4]int) string {
	var b strings.Builder
	b.WriteString("<w:" + name + ">")
	for _, side := range [4]struct {
		name string
		i    int
	}{{"top", 1}, {"left", 0}, {"bottom", 3}, {"right", 2}} {
		b.WriteString("<w:" + side.name + ` w:w="` + strconv.Itoa(pad[side.i]) + `" w:type="dxa"/>`)
	}
	b.WriteString("</w:" + name + ">")
	return b.String()
}

// borders writes the lines of a cell or a paragraph. Their widths are twentieths of
// a point in RTF and eighths here.
func borders(name string, brd [4]border) string {
	var b strings.Builder
	for i, e := range brd {
		if e.kind == "" {
			continue
		}
		b.WriteString("<w:" + [4]string{"top", "left", "bottom", "right"}[i] + e.attrs() + "/>")
	}
	if b.Len() == 0 {
		return ""
	}
	return "<w:" + name + ">" + b.String() + "</w:" + name + ">"
}

func (e border) attrs() string {
	a := ` w:val="` + e.kind + `" w:sz="` + strconv.Itoa(max(2, e.w*2/5)) + `"`
	if e.color != "" {
		a += ` w:color="` + e.color + `"`
	}
	if e.space != 0 {
		a += ` w:space="` + strconv.Itoa(e.space/20) + `"`
	}
	return a
}
