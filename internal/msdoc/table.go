package msdoc

import (
	"fmt"
	"slices"
	"strings"
)

func (d *doc) tableXML(list []block, depth int) string {
	type tableRow struct {
		row
		contents [][]block
	}
	var rows []tableRow
	var cells [][]block
	start := 0
	for i, p := range list {
		if p.depth != depth {
			continue
		}
		rowEnd, cellEnd := p.look.rowEnd, p.mark == 7
		if depth > 1 {
			rowEnd, cellEnd = p.look.innerRowEnd, p.look.cellEnd
		}
		switch {
		case rowEnd:
			r := tableRow{readRow(p.look.row), cells}
			if len(r.cells) > 0 {
				rows = append(rows, r)
			}
			cells, start = nil, i+1
		case cellEnd:
			cells = append(cells, list[start:i+1])
			start = i + 1
		}
	}
	if len(rows) == 0 { // not a table after all: keep the text
		flat := slices.Clone(list)
		for i := range flat {
			flat[i].depth = depth - 1
		}
		return d.group(flat, depth-1)
	}

	// Edges that differ by less than half a millimetre are one edge.
	var grid []int
	for _, r := range rows {
		grid = append(grid, r.edges...)
	}
	slices.Sort(grid)
	grid = slices.CompactFunc(grid, func(a, b int) bool { return max(a-b, b-a) < 28 })
	column := func(edge int) int {
		n, _ := slices.BinarySearch(grid, edge+1)
		return max(0, n-1)
	}

	var b strings.Builder
	first := rows[0]
	b.WriteString("<w:tbl><w:tblPr>")
	if w := first.where; first.floating {
		fmt.Fprintf(&b, `<w:tblpPr w:leftFromText="%d" w:rightFromText="%d" w:topFromText="%d" w:bottomFromText="%d"%s/>`, w.left, w.right, w.top, w.bottom, w.xml())
	}
	fmt.Fprintf(&b, `<w:tblW w:w="%d" w:type="dxa"/>`, grid[len(grid)-1]-grid[0])
	if first.align == 1 || first.align == 2 {
		fmt.Fprintf(&b, `<w:jc w:val="%s"/>`, [...]string{"", "center", "right"}[first.align])
	}
	pad := func(side string) int {
		if v, ok := first.pad[side]; ok {
			return v
		}
		if side == "left" || side == "right" {
			return max(first.gap, 0)
		}
		return 0
	}
	fmt.Fprintf(&b, `<w:tblInd w:w="%d" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblCellMar>`, grid[0])
	for _, side := range boxSides {
		fmt.Fprintf(&b, `<w:%s w:w="%d" w:type="dxa"/>`, side, pad(side))
	}
	b.WriteString("</w:tblCellMar></w:tblPr><w:tblGrid>")
	for i := 1; i < len(grid); i++ {
		fmt.Fprintf(&b, `<w:gridCol w:w="%d"/>`, grid[i]-grid[i-1])
	}
	b.WriteString("</w:tblGrid>")
	for n, r := range rows {
		b.WriteString("<w:tr><w:trPr>")
		if before := column(r.edges[0]); before > 0 {
			fmt.Fprintf(&b, `<w:gridBefore w:val="%d"/><w:wBefore w:w="%d" w:type="dxa"/>`, before, r.edges[0]-grid[0])
		}
		if r.noCut {
			b.WriteString("<w:cantSplit/>")
		}
		if r.height != 0 {
			fmt.Fprintf(&b, `<w:trHeight w:val="%d" w:hRule="%s"/>`, max(r.height, -r.height), map[bool]string{true: "exact", false: "atLeast"}[r.height < 0])
		}
		if r.header {
			b.WriteString("<w:tblHeader/>")
		}
		b.WriteString("</w:trPr>")
		for i := 0; i < len(r.cells); i++ {
			c, end := r.cells[i], i+1
			for end < len(r.cells) && r.cells[end].flags&2 != 0 {
				end++
			}
			span := column(r.edges[end]) - column(r.edges[i])
			if span < 1 && !(i == 0 && end == len(r.cells)) {
				i = end - 1
				continue
			}
			fmt.Fprintf(&b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:gridSpan w:val="%d"/>`, r.edges[end]-r.edges[i], max(span, 1))
			if c.rowsMerged&2 != 0 {
				b.WriteString(`<w:vMerge w:val="restart"/>`)
			} else if c.rowsMerged == 1 {
				b.WriteString(`<w:vMerge/>`)
			}
			lines := map[string]string{}
			for _, side := range boxSides {
				from := side
				if side == "top" && n > 0 || side == "bottom" && n < len(rows)-1 {
					from = "insideH"
				}
				if side == "left" && i > 0 || side == "right" && end < len(r.cells) {
					from = "insideV"
				}
				lines[side] = r.lines[from]
				if own := c.lines[side]; own != "" {
					lines[side] = own
				}
			}
			b.WriteString(bordersXML("tcBorders", boxSides, lines))
			if c.back != "" {
				fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, c.back)
			}
			if len(c.pad) > 0 {
				b.WriteString("<w:tcMar>")
				for _, side := range boxSides {
					if v, ok := c.pad[side]; ok {
						fmt.Fprintf(&b, `<w:%s w:w="%d" w:type="dxa"/>`, side, v)
					}
				}
				b.WriteString("</w:tcMar>")
			}
			// The flow of TC80: vertical, read upwards, letters turned.
			if flow := c.flags >> 2 & 7; flow&1 != 0 {
				turn := "tbRl"
				if flow&2 != 0 {
					turn = "btLr"
				}
				b.WriteString(`<w:textDirection w:val="` + turn + `"/>`)
			}
			if c.valign == 1 || c.valign == 2 {
				fmt.Fprintf(&b, `<w:vAlign w:val="%s"/>`, [...]string{"", "center", "bottom"}[c.valign])
			}
			b.WriteString("</w:tcPr>")
			content := ""
			if i < len(r.contents) {
				content = d.group(r.contents[i], depth)
			}
			if !strings.HasSuffix(content, "</w:p>") {
				content += "<w:p/>"
			}
			b.WriteString(content + "</w:tc>")
			i = end - 1
		}
		b.WriteString("</w:tr>")
	}
	b.WriteString("</w:tbl>")
	return b.String()
}
