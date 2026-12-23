package odsxlsx

import (
	"strings"
	"testing"
)

// drawNS adds the drawing and chart names that a picture or a chart brings.
const drawNS = odfNS +
	` xmlns:chart="urn:oasis:names:tc:opendocument:xmlns:chart:1.0"` +
	` xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0"`

// odsWith packs a workbook that also holds parts of its own, such as a picture
// or the object of a chart.
func odsWith(t *testing.T, tables string, extra map[string]string) []byte {
	t.Helper()
	content := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<office:document-content ` + drawNS + ` office:version="1.3">` +
		`<office:automatic-styles/><office:body><office:spreadsheet>` + tables +
		`</office:spreadsheet></office:body></office:document-content>`
	styles := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<office:document-styles ` + drawNS + ` office:version="1.3"><office:styles/>` +
		`<office:automatic-styles/><office:master-styles/></office:document-styles>`
	parts := map[string]string{
		"mimetype":              "application/vnd.oasis.opendocument.spreadsheet",
		"META-INF/manifest.xml": `<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0"><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>`,
		"content.xml":           content,
		"styles.xml":            styles,
	}
	for name, data := range extra {
		parts[name] = data
	}
	return zipOf(t, parts)
}

// TestDrawings checks a picture and a shape: where they sit, what they hold, and
// the parts and relationships that carry them.
func TestDrawings(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x03\x00\x00\x00\x02"
	in := odsWith(t, `<table:table table:name="S">
		<table:table-row>
			<table:table-cell><draw:frame svg:x="1in" svg:y="2in" svg:width="3in" svg:height="2in">`+
		`<draw:image xlink:href="Pictures/a.png" xlink:type="simple"/></draw:frame></table:table-cell>
			<table:table-cell><draw:custom-shape draw:style-name="gr1" svg:width="1in" svg:height="0.5in"`+
		` draw:transform="rotate (-0.47) translate (0.25in 0.5in)"><text:p>Box</text:p></draw:custom-shape></table:table-cell>
		</table:table-row>
	</table:table>`, map[string]string{"Pictures/a.png": png})
	parts := convert(t, in)

	drawing := parts["xl/drawings/drawing1.xml"]
	if n := strings.Count(drawing, "<xdr:oneCellAnchor"); n != 2 {
		t.Fatalf("%d anchors, want 2\n%s", n, drawing)
	}
	// the picture: 1 in from the left, 3 in wide, so 4 in from the left at the end
	if !strings.Contains(drawing, `<xdr:colOff>914400</xdr:colOff><xdr:row>0</xdr:row><xdr:rowOff>1828800</xdr:rowOff>`) {
		t.Errorf("the picture does not start at 1 in, 2 in\n%s", drawing)
	}
	if !strings.Contains(drawing, `<xdr:ext cx="2743200" cy="1828800"/>`) {
		t.Errorf("the picture is not 3 in by 2 in\n%s", drawing)
	}
	if !strings.Contains(parts["xl/media/image1.png"], png) {
		t.Errorf("the picture is not carried over: %q", parts["xl/media/image1.png"])
	}
	if !strings.Contains(parts["xl/drawings/_rels/drawing1.xml.rels"], `Target="../media/image1.png"`) {
		t.Errorf("the drawing names no picture\n%s", parts["xl/drawings/_rels/drawing1.xml.rels"])
	}
	if !strings.Contains(parts["[Content_Types].xml"], `Extension="png"`) {
		t.Errorf("png has no content type\n%s", parts["[Content_Types].xml"])
	}
	if !strings.Contains(parts["xl/worksheets/_rels/sheet1.xml.rels"], "drawing1.xml") {
		t.Errorf("the sheet names no drawing\n%s", parts["xl/worksheets/_rels/sheet1.xml.rels"])
	}
	// the shape: its turned corners start at .0236in .5in
	if !strings.Contains(drawing, `<xdr:colOff>21540</xdr:colOff>`) ||
		!strings.Contains(drawing, `<xdr:rowOff>457200</xdr:rowOff>`) {
		t.Errorf("the shape is not placed by its transform\n%s", drawing)
	}
	if !strings.Contains(drawing, `<a:xfrm rot="1615741">`) || !strings.Contains(drawing, `<a:ext cx="914400" cy="457200"/>`) {
		t.Errorf("the shape is not 1 in by 0.5 in\n%s", drawing)
	}
	if !strings.Contains(drawing, `<a:t>Box</a:t>`) {
		t.Errorf("the shape shows no text\n%s", drawing)
	}
}

// chartObject is the content of an object that holds a bar chart with two
// series and its numbers in a table of its own.
const chartObject = `<?xml version="1.0" encoding="UTF-8"?>` +
	`<office:document-content ` + drawNS + ` office:version="1.3"><office:body><office:chart>` +
	`<chart:chart chart:class="chart:bar">` +
	`<chart:title><text:p>Sales</text:p></chart:title>` +
	`<chart:legend chart:legend-position="bottom"/>` +
	`<chart:plot-area chart:style-name="ch3">` +
	`<chart:series chart:style-name="ch7" chart:values-cell-range-address="Sheet1.B1:B3"/>` +
	`<chart:series chart:style-name="ch8" chart:values-cell-range-address="Sheet1.C1:C3"/>` +
	`</chart:plot-area>` +
	`<table:table table:name="local-table">` +
	`<table:table-header-columns><table:table-column/></table:table-header-columns>` +
	`<table:table-header-rows><table:table-row>` +
	`<table:table-cell><text:p/></table:table-cell>` +
	`<table:table-cell office:value-type="string"><text:p>North</text:p></table:table-cell>` +
	`<table:table-cell office:value-type="string"><text:p>South</text:p></table:table-cell>` +
	`</table:table-row></table:table-header-rows>` +
	`<table:table-rows>` +
	`<table:table-row>` +
	`<table:table-cell office:value-type="string"><text:p>Q1</text:p></table:table-cell>` +
	`<table:table-cell office:value-type="float" office:value="10"><text:p>10</text:p>` +
	`<draw:g><svg:desc>Sheet1.B1:B3</svg:desc></draw:g></table:table-cell>` +
	`<table:table-cell office:value-type="float" office:value="20"><text:p>20</text:p>` +
	`<draw:g><svg:desc>Sheet1.C1:C3</svg:desc></draw:g></table:table-cell>` +
	`</table:table-row>` +
	`<table:table-row>` +
	`<table:table-cell office:value-type="string"><text:p>Q2</text:p></table:table-cell>` +
	`<table:table-cell office:value-type="float" office:value="11"><text:p>11</text:p></table:table-cell>` +
	`<table:table-cell office:value-type="float" office:value="22"><text:p>22</text:p></table:table-cell>` +
	`</table:table-row>` +
	`</table:table-rows>` +
	`</table:table>` +
	`</chart:chart></office:chart></office:body></office:document-content>`

// TestChart checks a chart: its kind, title, legend, the names of its series,
// their numbers, and the labels of their categories.
func TestChart(t *testing.T) {
	in := odsWith(t, `<table:table table:name="S">
		<table:table-row>
			<table:table-cell office:value-type="string"><text:p>a chart</text:p></table:table-cell>
			<table:table-cell><draw:frame svg:x="1in" svg:y="1in" svg:width="4in" svg:height="3in">`+
		`<draw:object xlink:href="./Object 1" xlink:type="simple"/></draw:frame></table:table-cell>
		</table:table-row>
	</table:table>`, map[string]string{"Object 1/content.xml": chartObject})
	parts := convert(t, in)

	chart := parts["xl/charts/chart1.xml"]
	if chart == "" {
		t.Fatalf("no chart part; parts: %v", names(parts))
	}
	for _, want := range []string{
		"<c:barChart>",                       // chart:class="chart:bar"
		"<a:t>Sales</a:t>",                   // the title
		`<c:legendPos val="b"/>`,             // legend position bottom
		"<c:v>North</c:v>",                   // the name of the first series
		"<c:v>South</c:v>",                   // and of the second
		"<c:ptCount val=\"2\"/>",             // two numbers in each series
		`<c:pt idx="0"><c:v>10</c:v></c:pt>`, // the numbers of the first series
		`<c:pt idx="1"><c:v>11</c:v></c:pt>`,
		`<c:pt idx="0"><c:v>20</c:v></c:pt>`, // and of the second
		`<c:pt idx="1"><c:v>22</c:v></c:pt>`,
		"<c:v>Q1</c:v>", // the category labels
		"<c:v>Q2</c:v>",
	} {
		if !strings.Contains(chart, want) {
			t.Errorf("the chart part does not hold %s\n%s", want, chart)
		}
	}
	if n := strings.Count(chart, "<c:ser>"); n != 2 {
		t.Errorf("%d series, want 2\n%s", n, chart)
	}
	if !strings.Contains(parts["xl/drawings/_rels/drawing1.xml.rels"], `Target="../charts/chart1.xml"`) {
		t.Errorf("the drawing names no chart\n%s", parts["xl/drawings/_rels/drawing1.xml.rels"])
	}
	if !strings.Contains(parts["[Content_Types].xml"], "chart+xml") {
		t.Errorf("charts have no content type\n%s", parts["[Content_Types].xml"])
	}
}

// TestBrokenDrawing checks that a broken picture or object is skipped and the
// rest of the sheet still prints.
func TestBrokenDrawing(t *testing.T) {
	in := odsWith(t, `<table:table table:name="S">
		<table:table-row>
			<table:table-cell office:value-type="string"><text:p>kept</text:p></table:table-cell>
			<table:table-cell><draw:frame svg:width="1in" svg:height="1in">`+
		`<draw:image xlink:href="Pictures/gone.png"/></draw:frame></table:table-cell>
			<table:table-cell><draw:frame svg:width="1in" svg:height="1in">`+
		`<draw:object xlink:href="./Object 9"/></draw:frame></table:table-cell>
		</table:table-row>
	</table:table>`, nil)
	parts := convert(t, in)
	if got := value(t, parts, "A1"); got != "kept" {
		t.Errorf("A1 = %q, want kept", got)
	}
	for name := range parts {
		if strings.Contains(name, "drawings/") || strings.Contains(name, "media/") {
			t.Errorf("a drawing was made for a missing part: %s", name)
		}
	}
}

// names lists the parts of a workbook, for a message.
func names(parts map[string]string) []string {
	out := make([]string, 0, len(parts))
	for name := range parts {
		out = append(out, name)
	}
	return out
}
