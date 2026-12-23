package odsxlsx

import (
	"fmt"
	"strings"

	"github.com/itsgiahung/topdf/internal/odppptx"
)

// frame is one drawing of a sheet and the cell its top left corner sits in.
type frame struct {
	node     *el
	row, col int // counted from 1; 0 is the sheet itself
}

// drawPart is the drawing part of one sheet, with the parts that it names.
type drawPart struct {
	name  string // "xl/drawings/drawing1.xml"
	xml   string
	rels  string
	parts []namedPart
}

type namedPart struct {
	name string
	data []byte
}

// drawBuilder collects the anchors of one drawing and what they name.
type drawBuilder struct {
	rels  strings.Builder
	parts []namedPart
	count int
}

const maxShapes = 200 // anchors in one drawing

// drawing builds the drawing part of a sheet, or nil when it has none.
func (b *book) drawing(s *sheet) *drawPart {
	var body strings.Builder
	if len(s.frames) > 0 && b.shapes == nil {
		var err error
		if b.shapes, err = odppptx.ReadShapes(b.f); err != nil {
			return nil
		}
	}
	db := &drawBuilder{}
	for _, f := range s.frames {
		if db.count >= maxShapes {
			break
		}
		if a := b.anchor(f, db); a != "" {
			body.WriteString(a)
			db.count++
		}
	}
	if db.count == 0 {
		return nil
	}
	d := &drawPart{parts: db.parts}
	d.xml = xmlHead + `<xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"` +
		` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"` +
		` xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"` + // shapes come as those of slides
		` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + body.String() + `</xdr:wsDr>`
	d.rels = xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + b.shapes.Rels() + db.rels.String() + `</Relationships>`
	return d
}

// anchor writes one drawing at its place, and the parts it needs.
func (b *book) anchor(f frame, db *drawBuilder) string {
	var body string
	var x, y, w, h int64
	if obj := f.node.kid("object"); obj != nil {
		x, y, w, h = emu(f.node.attr("x")), emu(f.node.attr("y")), emu(f.node.attr("width")), emu(f.node.attr("height"))
		if w > 0 && h > 0 {
			body = b.chartFrame(strings.TrimPrefix(obj.attr("href"), "./"), w, h, db)
		}
	}
	if body == "" { // also the picture that stands for an object that is no chart
		var shapes string
		if shapes, x, y, w, h = b.shapes.Draw(b.numbers[f.node]); shapes == "" {
			return ""
		}
		place := fmt.Sprintf(`="%d" y="%d"/><a:%%s cx="%d" cy="%d"/>`, x, y, w, h)
		body = `<xdr:grpSp><xdr:grpSpPr><a:xfrm><a:off x` + fmt.Sprintf(place, "ext") + `<a:chOff x` + fmt.Sprintf(place, "chExt") +
			`</a:xfrm></xdr:grpSpPr>` + shapes + `</xdr:grpSp>`
	}
	size := fmt.Sprintf(`<xdr:ext cx="%d" cy="%d"/>`, w, h) + body + `<xdr:clientData/>`
	if f.row == 0 { // it stands on the sheet, not in a cell
		return fmt.Sprintf(`<xdr:absoluteAnchor><xdr:pos x="%d" y="%d"/>`, x, y) + size + `</xdr:absoluteAnchor>`
	}
	return fmt.Sprintf(`<xdr:oneCellAnchor><xdr:from><xdr:col>%d</xdr:col><xdr:colOff>%d</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>%d</xdr:rowOff></xdr:from>`,
		f.col-1, x, f.row-1, y) + size + `</xdr:oneCellAnchor>`
}

// chartFrame makes a chart part and the frame that shows it.
func (b *book) chartFrame(dir string, w, h int64, db *drawBuilder) string {
	xml := odppptx.Chart(b.f, dir, &b.nodes)
	if xml == nil {
		return ""
	}
	b.charts++
	part := fmt.Sprintf("chart%d.xml", b.charts)
	db.parts = append(db.parts, namedPart{"xl/charts/" + part, xml})
	fmt.Fprintf(&db.rels, `<Relationship Id="chart%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart" Target="../charts/%s"/>`, b.charts, part)
	return fmt.Sprintf(`<xdr:graphicFrame><xdr:nvGraphicFramePr><xdr:cNvPr id="%d" name="Chart %d"/><xdr:cNvGraphicFramePr/></xdr:nvGraphicFramePr>`+
		`<xdr:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></xdr:xfrm>`+
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart r:id="chart%d"/></a:graphicData></a:graphic></xdr:graphicFrame>`,
		db.count+1, b.charts, w, h, b.charts)
}

// emu turns an ODF length into EMU; 1in is 914400 EMU.
func emu(s string) int64 {
	v, ok := inch(s)
	if !ok || v < 0 {
		return 0
	}
	return int64(v * 914400)
}
