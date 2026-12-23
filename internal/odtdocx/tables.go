package odtdocx

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// maxCols bounds the columns of a table; Word has 63.
const maxCols = 256

// cell is one cell of a table row, at the column it starts in.
type cell struct {
	node  *node
	col   int
	span  int  // columns
	rows  int  // rows, 1 for the most
	under bool // covered by the cell above
}

// row is one row of a table.
type row struct {
	node   *node
	cells  []cell
	header bool
}

// table writes a table with its columns, spans and looks.
func (d *doc) table(n *node) error {
	props := d.merged("table", n.a("table:style-name"), false)
	if props.a("fo:break-before") == "page" || props.a("table:display") == "false" {
		if props.a("table:display") == "false" {
			return nil
		}
		d.brk = true
	}
	for _, s := range d.chain("table", n.a("table:style-name")) {
		if m := s.a("style:master-page-name"); m != "" && d.w == nil {
			if err := d.newPage(m, 0); err != nil {
				return err
			}
		}
	}
	rows, err := d.tableRows(n)
	if err != nil {
		return err
	}
	grid := 1
	for _, r := range rows {
		for _, c := range r.cells {
			grid = max(grid, c.col+c.span)
		}
	}
	widths := d.colWidths(n, props, grid)
	total := 0.0
	for _, w := range widths {
		total += w
	}
	var b strings.Builder
	b.WriteString("<w:tbl><w:tblPr>")
	if props.a("style:writing-mode") == "rl-tb" {
		b.WriteString("<w:bidiVisual/>")
	}
	fmt.Fprintf(&b, `<w:tblW w:w="%d" w:type="dxa"/>`, twips(total))
	switch props.a("table:align") {
	case "center":
		b.WriteString(`<w:jc w:val="center"/>`)
	case "right":
		b.WriteString(`<w:jc w:val="right"/>`)
	default:
		if ind, _ := length(props.a("fo:margin-left")); ind != 0 {
			fmt.Fprintf(&b, `<w:tblInd w:w="%d" w:type="dxa"/>`, twips(ind))
		}
	}
	b.WriteString(`<w:tblLayout w:type="fixed"/><w:tblCellMar><w:left w:w="0" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for _, w := range widths {
		fmt.Fprintf(&b, `<w:gridCol w:w="%d"/>`, twips(w))
	}
	b.WriteString("</w:tblGrid>")
	for _, r := range rows {
		rp := d.merged("table-row", r.node.a("table:style-name"), false)
		b.WriteString("<w:tr><w:trPr>")
		if pt, ok := length(rp.a("style:row-height")); ok {
			fmt.Fprintf(&b, `<w:trHeight w:val="%d" w:hRule="exact"/>`, max(twips(pt), 1))
		} else if pt, ok := length(rp.a("style:min-row-height")); ok && pt > 0 {
			fmt.Fprintf(&b, `<w:trHeight w:val="%d" w:hRule="atLeast"/>`, twips(pt))
		}
		if r.header {
			b.WriteString("<w:tblHeader/>")
		}
		if rp.a("fo:keep-together") == "always" {
			b.WriteString("<w:cantSplit/>")
		}
		b.WriteString("</w:trPr>")
		at := 0
		fill := func(to int) {
			for ; at < to; at++ {
				fmt.Fprintf(&b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p/></w:tc>`, twips(widths[at]))
			}
		}
		for _, c := range r.cells {
			fill(c.col)
			w := 0.0
			for _, x := range widths[c.col : c.col+c.span] {
				w += x
			}
			bg := color(rp.a("fo:background-color"))
			if bg == "" {
				bg = color(props.a("fo:background-color"))
			}
			if err := d.tableCell(&b, c, w, bg); err != nil {
				return err
			}
			at = c.col + c.span
		}
		fill(len(widths))
		b.WriteString("</w:tr>")
		if b.Len() > maxOut {
			return ooxml.ErrTooBig
		}
	}
	b.WriteString("</w:tbl>")
	d.write(b.String())
	if props.a("fo:break-after") == "page" {
		d.brk = true
	}
	return nil
}

// tableCell writes one cell with its looks and its blocks.
func (d *doc) tableCell(b *strings.Builder, c cell, width float64, bg string) error {
	fmt.Fprintf(b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, twips(width))
	if c.span > 1 {
		fmt.Fprintf(b, `<w:gridSpan w:val="%d"/>`, c.span)
	}
	switch {
	case c.under:
		b.WriteString("<w:vMerge/>")
	case c.rows > 1:
		b.WriteString(`<w:vMerge w:val="restart"/>`)
	}
	props := d.merged("table-cell", c.node.a("table:style-name"), false)
	var looks box
	readBox(props, &looks.sides)
	if looks.any() {
		b.WriteString(looks.xml("tcBorders"))
	}
	if own := color(props.a("fo:background-color")); own != "" {
		bg = own
	}
	if bg != "" {
		fmt.Fprintf(b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, bg)
	}
	b.WriteString("<w:tcMar>")
	for i, name := range [4]string{"top", "right", "bottom", "left"} {
		fmt.Fprintf(b, `<w:%s w:w="%d" w:type="dxa"/>`, name, max(twips(looks.sides[i].pad), 0))
	}
	b.WriteString("</w:tcMar>")
	if strings.HasPrefix(props.a("style:writing-mode"), "tb") {
		b.WriteString(`<w:textDirection w:val="tbRl"/>`)
	}
	switch props.a("style:vertical-align") {
	case "middle":
		b.WriteString(`<w:vAlign w:val="center"/>`)
	case "bottom":
		b.WriteString(`<w:vAlign w:val="bottom"/>`)
	}
	b.WriteString("</w:tcPr>")
	if c.under {
		b.WriteString("<w:p/></w:tc>")
		return nil
	}
	body, err := d.apart(c.node, width-looks.sides[1].pad-looks.sides[3].pad)
	if err != nil {
		return err
	}
	b.Write(body)
	b.WriteString("</w:tc>")
	return nil
}

// tableRows puts every cell in its columns.
func (d *doc) tableRows(n *node) (rows []row, err error) {
	var below [maxCols]cell // the cell that reaches into the next rows, by its first column
	var add func(*node, bool)
	add = func(parent *node, header bool) {
		for _, k := range parent.kids {
			switch k.name {
			case "table-row":
				for range min(max(num(k.a("table:number-rows-repeated"), 1), 1), 100) {
					if err = d.tick(); err != nil {
						return
					}
					r := row{node: k, header: header}
					at := 0 // the next free column
					put := func() bool {
						for at < maxCols && below[at].rows > 1 {
							c := &below[at]
							c.rows--
							d.work--
							r.cells = append(r.cells, cell{node: c.node, col: at, span: c.span, under: true})
							at += c.span
						}
						return at < maxCols
					}
					skip := 0 // cells covered by the one to their left
					for _, c := range k.kids {
						covered := c.name == "covered-table-cell"
						if c.name != "table-cell" && !covered {
							continue
						}
						for range min(max(num(c.a("table:number-columns-repeated"), 1), 1), maxCols) {
							if covered && skip > 0 {
								skip--
								continue
							}
							if covered { // by a cell above, which put writes
								continue
							}
							if !put() {
								break
							}
							if err = d.tick(); err != nil {
								return
							}
							span := min(max(num(c.a("table:number-columns-spanned"), 1), 1), maxCols-at)
							x := cell{node: c, col: at, span: span, rows: min(max(num(c.a("table:number-rows-spanned"), 1), 1), 1e6)}
							// A cell of another row in the way cuts this one short.
							for i := at + 1; i < at+x.span; i++ {
								if below[i].rows > 1 {
									x.span = i - at
								}
							}
							r.cells = append(r.cells, x)
							below[at] = x
							at += x.span
							skip = x.span - 1
						}
					}
					put()
					rows = append(rows, r)
				}
			case "table-header-rows":
				add(k, true)
			case "table-row-group", "table-rows":
				add(k, header)
			}
			if err != nil {
				return
			}
		}
	}
	add(n, false)
	return rows, err
}

// colWidths gives the width of each column in points: as the file has them,
// stretched to the width of the table when that is a share of the text.
func (d *doc) colWidths(n, props *node, grid int) []float64 {
	var widths, shares []float64
	var add func(*node)
	add = func(parent *node) {
		for _, k := range parent.kids {
			switch k.name {
			case "table-column":
				cp := d.merged("table-column", k.a("table:style-name"), false)
				w, _ := length(cp.a("style:column-width"))
				share, _ := strconv.ParseFloat(strings.TrimSuffix(cp.a("style:rel-column-width"), "*"), 64)
				if !(share > 0 && share < 1e9) {
					share = 0
				}
				for range min(max(num(k.a("table:number-columns-repeated"), 1), 1), maxCols) {
					if len(widths) < maxCols {
						widths, shares = append(widths, max(w, 0)), append(shares, share)
					}
				}
			case "table-column-group", "table-columns", "table-header-columns":
				add(k)
			}
		}
	}
	add(n)
	for len(widths) < grid {
		widths, shares = append(widths, 0), append(shares, 0)
	}
	left, _ := length(props.a("fo:margin-left"))
	right, _ := length(props.a("fo:margin-right"))
	want, fixed := length(props.a("style:width"))
	if k, ok := percent(props.a("style:rel-width")); ok && k > 0 {
		want, fixed = d.textW*k, true
	}
	if align := props.a("table:align"); align == "" || align == "margins" {
		want, fixed = d.textW-left-right, true
	}
	if !fixed || want <= 0 {
		want = max(d.textW-left-right, 20)
	}
	sum, share, none := 0.0, 0.0, 0.0
	for i, w := range widths {
		sum += w
		share += shares[i]
		if w == 0 {
			none++
		}
	}
	for i := range widths {
		switch {
		case none > 0 && share > 0: // only shares are sure to be there
			widths[i] = want * shares[i] / share
		case none > 0 && widths[i] == 0:
			widths[i] = max(want-sum, 0) / none
		case none == 0 && fixed:
			widths[i] *= want / sum
		}
		widths[i] = max(widths[i], 1)
	}
	return widths
}

// readBox reads the borders of a set of properties and the room within them:
// what holds for all four sides first, each side after it.
func readBox(props *node, sides *[4]border) {
	side := func(b *border, v, pad string) {
		if v != "" {
			old := b.pad
			*b = readBorder(v)
			b.pad = old
		}
		if pt, ok := length(pad); ok {
			b.pad = pt
		}
	}
	for i := range sides {
		side(&sides[i], props.a("fo:border"), props.a("fo:padding"))
	}
	for i, name := range [4]string{"top", "right", "bottom", "left"} {
		side(&sides[i], props.a("fo:border-"+name), props.a("fo:padding-"+name))
	}
}
