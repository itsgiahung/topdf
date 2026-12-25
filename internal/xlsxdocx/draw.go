package xlsxdocx

import (
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/drawml"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// drawing is a shape, picture or chart at its place on the sheet, in points.
type drawing struct {
	node       *ooxml.Node
	x, y, w, h float64
	cells      bool   // from one cell to another
	image      string // the part of a picture, when there is no node
}

func (s *sheet) readDrawings(part string) error {
	if part == "" {
		return nil
	}
	root, err := s.b.f.XML(part)
	if err != nil || root == nil {
		return err
	}
	if s.rels, err = s.b.f.Rels(part); err != nil {
		return err
	}
	size := func(n *ooxml.Node, a, b string) (x, y float64) {
		return float64(n.Int(a, 0)) / 12700, float64(n.Int(b, 0)) / 12700
	}
	for _, n := range root.Kids {
		d := drawing{}
		switch n.Name {
		case "absoluteAnchor":
			d.x, d.y = size(n.Kid("pos"), "x", "y")
			d.w, d.h = size(n.Kid("ext"), "cx", "cy")
		case "oneCellAnchor":
			d.x, d.y = s.corner(n.Kid("from"))
			d.w, d.h = size(n.Kid("ext"), "cx", "cy")
		case "twoCellAnchor":
			d.x, d.y = s.corner(n.Kid("from"))
			x, y := s.corner(n.Kid("to"))
			d.w, d.h, d.cells = x-d.x, y-d.y, true
		default:
			continue
		}
		if data := n.Kid("clientData"); data != nil && !data.Bool("fPrintsWithSheet", true) || len(s.drawings) == 2000 {
			continue
		}
		for _, k := range n.Kids {
			switch k.Name {
			case "sp", "pic", "graphicFrame", "grpSp", "cxnSp":
				d.node = k
			}
		}
		if d.node == nil {
			continue
		}
		if s.chart { // the whole page is the chart
			d.x, d.y = 0, 0
			d.w, d.h = s.room()
		} else if d.w <= 0 && d.h <= 0 || d.w < 0 || d.h < 0 {
			continue
		}
		s.drawings = append(s.drawings, d)
	}
	return nil
}

// corner reads a place that is given as a cell and a way into it.
func (s *sheet) corner(n *ooxml.Node) (x, y float64) {
	read := func(name string) float64 {
		k := n.Kid(name)
		if k == nil {
			return 0
		}
		v, _ := strconv.ParseInt(strings.TrimSpace(k.Text), 10, 32)
		return float64(max(0, v))
	}
	col, row := int(min(maxCol, read("col")+1)), int(min(maxRow, read("row")+1))
	return s.colX[col] + min(s.width(col), read("colOff")/12700), s.rowY(row) + min(s.height(row), read("rowOff")/12700)
}

// draw adds the drawings of the page to over; charts are frames of their own,
// which go before the table.
func (p *page) draw(over *strings.Builder) string {
	s := p.s
	if len(s.drawings) == 0 {
		return ""
	}
	x0, y0, x1, y1 := 0.0, 0.0, 1e9, 1e9 // the part of the sheet on this page
	dx, dy := 0.0, 0.0
	if !s.chart {
		if p.headCs == len(p.cols) || p.headRows == len(p.rows) {
			return ""
		}
		x0, x1 = s.colX[p.cols[p.headCs]], s.colX[p.cols[len(p.cols)-1]+1]
		y0, y1 = s.rowY(p.rows[p.headRows]), s.rowY(p.rows[len(p.rows)-1]+1)
		dx, dy = p.xs[p.headCs], p.ys[p.headRows]
	}
	c := &drawml.Context{File: s.b.f, Rels: s.rels, Theme: s.b.theme, Doc: &s.b.doc, Cells: s.b.values}
	_, height := s.size()
	c.Bottom = int64((height - s.margin[3]) * 12700)
	var frames strings.Builder
	for _, d := range s.drawings {
		if d.x >= x1 || d.y >= y1 || d.x+d.w <= x0 && d.w > 0 || d.y+d.h <= y0 && d.h > 0 || s.b.full() {
			continue
		}
		at := drawml.Box{X: int64((p.left + dx + (d.x-x0)*p.scale) * 12700), Y: int64((p.top + dy + (d.y-y0)*p.scale) * 12700),
			W: int64(d.w * p.scale * 12700), H: int64(d.h * p.scale * 12700)}
		if d.cells && drawml.OnSide(d.node) { // anchored by the box one sees
			at = drawml.Box{X: at.X + (at.W-at.H)/2, Y: at.Y + (at.H-at.W)/2, W: at.H, H: at.W}
		}
		var runs, frame string
		var err error
		if d.node == nil {
			runs = c.Picture(d.image, at)
		} else {
			runs, frame, err = c.Draw(d.node, at)
		}
		if err != nil {
			continue // one that cannot be drawn leaves the others alone
		}
		if frame == "" { // over the cells; what belongs to a chart stays under it
			runs = strings.ReplaceAll(runs, `behindDoc="1"`, `behindDoc="0"`)
		}
		over.WriteString(runs)
		frames.WriteString(frame)
		if !s.chart {
			p.trim(over, at, dx, dy)
		}
	}
	return frames.String()
}

// trim paints over what of a drawing stands in the margins: it goes on, on the
// page next to this one.
func (p *page) trim(over *strings.Builder, at drawml.Box, dx, dy float64) {
	x0, y0 := float64(at.X)/12700-p.left, float64(at.Y)/12700-p.top
	x1, y1 := x0+float64(at.W)/12700, y0+float64(at.H)/12700
	right, bottom := p.xs[len(p.xs)-1], p.ys[len(p.ys)-1]
	const line = 2 // points: the outline stands half outside
	for _, b := range []box{
		{x0 - line, y0 - line, dx - x0 + line, y1 - y0 + 2*line},
		{right, y0 - line, x1 - right + line, y1 - y0 + 2*line},
		{x0 - line, y0 - line, x1 - x0 + 2*line, dy - y0 + line},
		{x0 - line, bottom, x1 - x0 + 2*line, y1 - bottom + line},
	} {
		if b.w > line && b.h > line {
			over.WriteString(p.shape(b, 0, false, `<a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill>`, ""))
		}
	}
}

// values reads cells for a chart. Those of a hidden sheet are not at hand.
func (b *book) values(ref string) (out []string, format string, numbers bool) {
	i := strings.LastIndexByte(ref, '!')
	where := rects(ref)
	if i < 0 || len(where) == 0 {
		return nil, "", false
	}
	name, numbers := strings.ReplaceAll(strings.Trim(ref[:i], "'"), "''", "'"), true
	for _, s := range b.sheets {
		if s.name != name {
			continue
		}
		a := where[0]
		for r := a.r0; r <= a.r1; r++ {
			for c := a.c0; c <= a.c1; c++ {
				if len(out) == 2000 {
					return out, format, numbers
				}
				k := s.rows[r].cell(c)
				if k != nil && k.kind == 'n' && format == "" {
					format = b.st.code(b.st.at(k.style).num)
				}
				numbers = numbers && (k == nil || k.kind == 0 || k.kind == 'n')
				out = append(out, valueOf(k).text())
			}
		}
	}
	return out, format, numbers
}

// readObjects finds the files put into a sheet (PDF, formula, Visio drawing…).
// Each shows as a picture that the old drawing of the sheet places, from cell
// to cell, the way into a cell in pixels.
func (s *sheet) readObjects(part string) error {
	if part == "" {
		return nil
	}
	root, err := s.b.f.XML(part)
	if err != nil {
		return nil // VML need not be XML; the page prints without the picture
	}
	rels, err := s.b.f.Rels(part)
	if err != nil {
		return err
	}
	for _, n := range root.All("shape") {
		data := n.Kid("ClientData")
		image := rels[n.Kid("imagedata").RID("relid")].Target
		if image == "" || data.Attr("ObjectType") != "Pict" || data.Kid("PrintObject") != nil && strings.EqualFold(strings.TrimSpace(data.Kid("PrintObject").Text), "False") || len(s.drawings) == 2000 {
			continue
		}
		var at [8]float64
		anchor := data.Kid("Anchor")
		if anchor == nil {
			continue
		}
		fields := strings.Split(anchor.Text, ",")
		if len(fields) != len(at) {
			continue
		}
		for i, f := range fields {
			v, _ := strconv.Atoi(strings.TrimSpace(f))
			at[i] = float64(max(0, v))
		}
		place := func(col, dx, row, dy float64) (x, y float64) {
			c, r := int(min(maxCol, col+1)), int(min(maxRow, row+1))
			return s.colX[c] + min(s.width(c), dx*0.75), s.rowY(r) + min(s.height(r), dy*0.75)
		}
		x, y := place(at[0], at[1], at[2], at[3])
		x1, y1 := place(at[4], at[5], at[6], at[7])
		if x1 > x && y1 > y {
			s.drawings = append(s.drawings, drawing{image: image, x: x, y: y, w: x1 - x, h: y1 - y})
		}
	}
	return nil
}
