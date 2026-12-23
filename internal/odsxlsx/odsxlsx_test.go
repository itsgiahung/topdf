package odsxlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// namespaces that the test files use.
const odfNS = `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"` +
	` xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0"` +
	` xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0"` +
	` xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0"` +
	` xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0"` +
	` xmlns:number="urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0"` +
	` xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0"` +
	` xmlns:calcext="urn:org:documentfoundation:names:experimental:calc:xmlns:calcext:1.0"` +
	` xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0"`

// ods packs a workbook whose content holds the automatic styles and tables
// that the test writes, and whose styles.xml is the usual empty one.
func ods(t *testing.T, auto, tables string) []byte {
	t.Helper()
	content := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<office:document-content ` + odfNS + ` office:version="1.3">` +
		`<office:automatic-styles>` + auto + `</office:automatic-styles>` +
		`<office:body><office:spreadsheet>` + tables + `</office:spreadsheet></office:body></office:document-content>`
	styles := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<office:document-styles ` + odfNS + ` office:version="1.3"><office:styles/>` +
		`<office:automatic-styles/><office:master-styles/></office:document-styles>`
	return zipOf(t, map[string]string{
		"mimetype":              "application/vnd.oasis.opendocument.spreadsheet",
		"META-INF/manifest.xml": `<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0"><manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>`,
		"content.xml":           content,
		"styles.xml":            styles,
		"settings.xml":          `<?xml version="1.0"?><office:document-settings ` + odfNS + `/>`,
	})
}

func zipOf(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range sortedKeys(parts) {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// xslt turns a workbook into its parts.
func xslt(t *testing.T, book []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatalf("the result is not a zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if _, err := b.ReadFrom(r); err != nil {
			t.Fatal(err)
		}
		r.Close()
		out[f.Name] = b.String()
	}
	return out
}

// convert converts and unpacks in one go.
func convert(t *testing.T, in []byte) map[string]string {
	t.Helper()
	out, err := ToXlsx(in)
	if err != nil {
		t.Fatalf("ToXlsx: %v", err)
	}
	return xslt(t, out)
}

// value gives the number or the text of one cell of the first sheet.
func value(t *testing.T, parts map[string]string, ref string) string {
	t.Helper()
	sheet := parts["xl/worksheets/sheet1.xml"]
	at := strings.Index(sheet, `<c r="`+ref+`"`)
	if at < 0 {
		t.Fatalf("no cell %s in\n%s", ref, sheet)
	}
	rest := sheet[at:]
	if i := strings.Index(rest, `</c>`); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.Index(rest, "<v>"); i >= 0 {
		return rest[i+3 : i+3+strings.Index(rest[i+3:], "</v>")]
	}
	if i := strings.Index(rest, "<t"); i >= 0 {
		body := rest[i:]
		body = body[strings.Index(body, ">")+1:]
		return body[:strings.Index(body, "</t>")]
	}
	return ""
}

// cellNumber gives the number of one cell, parsed.
func cellNumber(t *testing.T, parts map[string]string, ref string) float64 {
	t.Helper()
	v := value(t, parts, ref)
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		t.Fatalf("%s is %q, not a number", ref, v)
	}
	return f
}

// present tells whether a part holds a piece of text.
func present(t *testing.T, parts map[string]string, part, want string) {
	t.Helper()
	if !strings.Contains(parts[part], want) {
		t.Errorf("%s does not hold %s\n%s", part, want, parts[part])
	}
}

// absent tells whether a part is free of a piece of text.
func absent(t *testing.T, parts map[string]string, part, unwanted string) {
	t.Helper()
	if strings.Contains(parts[part], unwanted) {
		t.Errorf("%s holds %s and should not\n%s", part, unwanted, parts[part])
	}
}

func TestToXlsxValues(t *testing.T) {
	in := ods(t, ``, `<table:table table:name="S">
		<table:table-column table:style-name="co1"/>
		<table:table-row>
			<table:table-cell office:value-type="float" office:value="1.5"><text:p>1.5</text:p></table:table-cell>
			<table:table-cell office:value-type="percentage" office:value="0.25"><text:p>25%</text:p></table:table-cell>
			<table:table-cell office:value-type="date" office:date-value="2024-03-01"><text:p>2024-03-01</text:p></table:table-cell>
			<table:table-cell office:value-type="time" office:time-value="PT12H30M00S"><text:p>12:30:00</text:p></table:table-cell>
			<table:table-cell office:value-type="boolean" office:boolean-value="true"><text:p>TRUE</text:p></table:table-cell>
			<table:table-cell office:value-type="boolean" office:boolean-value="false"><text:p>FALSE</text:p></table:table-cell>
			<table:table-cell office:value-type="string"><text:p>Hi</text:p></table:table-cell>
			<table:table-cell office:value-type="float" office:value="-0.75"><text:p>-0.75</text:p></table:table-cell>
		</table:table-row>
	</table:table>`)
	parts := convert(t, in)
	if got := cellNumber(t, parts, "A1"); got != 1.5 {
		t.Errorf("A1 = %v, want 1.5", got)
	}
	if got := cellNumber(t, parts, "B1"); got != 0.25 {
		t.Errorf("B1 = %v, want 0.25", got)
	}
	if got := cellNumber(t, parts, "C1"); got != 45352 { // days from 1899-12-30 to 2024-03-01
		t.Errorf("C1 = %v, want 45352", got)
	}
	if got := cellNumber(t, parts, "D1"); got != 12.5/24 {
		t.Errorf("D1 = %v, want %v", got, 12.5/24)
	}
	if got := value(t, parts, "E1"); got != "1" {
		t.Errorf("E1 = %q, want 1", got)
	}
	if got := value(t, parts, "F1"); got != "0" {
		t.Errorf("F1 = %q, want 0", got)
	}
	if got := value(t, parts, "G1"); got != "Hi" {
		t.Errorf("G1 = %q, want Hi", got)
	}
	if got := cellNumber(t, parts, "H1"); got != -0.75 {
		t.Errorf("H1 = %v, want -0.75", got)
	}
}

func TestToXlsxText(t *testing.T) {
	in := ods(t, `<style:style style:name="T1" style:family="text"><style:text-properties fo:font-weight="bold" fo:color="#ff0000"/></style:style>`,
		`<table:table table:name="S"><table:table-row>
		<table:table-cell office:value-type="string"><text:p>a<text:s text:c="3"/>b<text:tab/>c<text:line-break/>d</text:p></table:table-cell>
		<table:table-cell office:value-type="string"><text:p>one</text:p><text:p>two</text:p></table:table-cell>
		<table:table-cell office:value-type="string"><text:p><text:span text:style-name="T1">bold &amp; red</text:span> plain</text:p></table:table-cell>
	</table:table-row></table:table>`)
	parts := convert(t, in)
	if got := value(t, parts, "A1"); got != "a   b\tc\nd" {
		t.Errorf("A1 = %q", got)
	}
	if got := value(t, parts, "B1"); got != "one\ntwo" {
		t.Errorf("B1 = %q", got)
	}
	// rich text: two runs, the first bold and red
	sheet := parts["xl/worksheets/sheet1.xml"]
	if !strings.Contains(sheet, `<r><rPr><rFont val="Liberation Sans"/><sz val="10"/><b/><color rgb="FFFF0000"/></rPr><t xml:space="preserve">bold &amp; red</t></r>`) {
		t.Errorf("the bold red run is missing:\n%s", sheet)
	}
	if !strings.Contains(sheet, `<t xml:space="preserve"> plain</t>`) {
		t.Errorf("the plain run is missing:\n%s", sheet)
	}
}

func TestToXlsxLooks(t *testing.T) {
	auto := `
	<style:style style:name="ce1" style:family="table-cell">
		<style:table-cell-properties fo:background-color="#00ff00" fo:border="1.5pt solid #000000"
			fo:wrap-option="wrap" style:vertical-align="middle" style:rotation-angle="90"/>
		<style:paragraph-properties fo:text-align="center" fo:margin-left="0.1in"/>
		<style:text-properties fo:font-size="12pt" fo:font-weight="bold" fo:font-style="italic"
			style:text-underline-style="solid" style:text-underline-type="double" style:text-line-through-style="solid"
			fo:color="#0000ff" style:font-name="Courier New"/>
	</style:style>`
	in := ods(t, auto, `<table:table table:name="S"><table:table-row>
		<table:table-cell table:style-name="ce1" office:value-type="string"><text:p>x</text:p></table:table-cell>
	</table:table-row></table:table>`)
	parts := convert(t, in)
	for _, want := range []string{
		`<name val="Courier New"/>`, `<sz val="12"/>`, `<b/>`, `<i/>`, `<u val="double"/>`, `<strike/>`,
		`<color rgb="FF0000FF"/>`,
		`<patternFill patternType="solid"><fgColor rgb="FF00FF00"/>`,
		`<left style="medium"><color rgb="FF000000"/>`,
		`horizontal="center"`, `vertical="center"`, `wrapText="1"`, `textRotation="90"`,
	} {
		present(t, parts, "xl/styles.xml", want)
	}
	// 0.1in of margin is 14.4 twips a unit of round 250, that is one indent
	present(t, parts, "xl/styles.xml", `indent="1"`)
}

func TestToXlsxSheet(t *testing.T) {
	auto := `<style:style style:name="co1" style:family="table-column"><style:table-column-properties style:column-width="1in"/></style:style>
	<style:style style:name="ro1" style:family="table-row"><style:table-row-properties style:row-height="0.25in" fo:break-before="page"/></style:style>
	<style:style style:name="ro2" style:family="table-row"><style:table-row-properties style:row-height="0.5in" style:use-optimal-row-height="true"/></style:style>
	<style:style style:name="ro3" style:family="table-row"><style:table-row-properties fo:break-before="page"/></style:style>`
	in := ods(t, auto, `<table:table table:name="A/B:C" table:print-ranges="A/B:C.A1:A/B:C.B2">
		<table:table-column table:style-name="co1" table:number-columns-repeated="2"/>
		<table:table-header-rows><table:table-row table:style-name="ro1">
			<table:table-cell office:value-type="string"><text:p>top</text:p></table:table-cell>
			<table:table-cell office:value-type="string"><text:p>right</text:p></table:table-cell>
		</table:table-row></table:table-header-rows>
		<table:table-row table:style-name="ro2">
			<table:table-cell office:value-type="string" table:number-columns-spanned="2" table:number-rows-spanned="2"><text:p>wide</text:p></table:table-cell>
			<table:covered-table-cell/>
			<table:table-cell table:number-columns-repeated="1000000"/>
		</table:table-row>
		<table:table-row table:style-name="ro2"><table:covered-table-cell table:number-columns-repeated="2"/></table:table-row>
		<table:table-row table:style-name="ro3"><table:table-cell office:value-type="string"><text:p>after the break</text:p></table:table-cell></table:table-row>
	</table:table>
	<table:table table:name="Gone" table:display="false"><table:table-row><table:table-cell office:value-type="string"><text:p>hidden</text:p></table:table-cell></table:table-row></table:table>`)
	parts := convert(t, in)
	// names lose the characters that Excel forbids, and stay apart
	present(t, parts, "xl/workbook.xml", `<sheet name="A B C" sheetId="1" r:id="rId1"/>`)
	present(t, parts, "xl/workbook.xml", `<sheet name="Gone" sheetId="2" r:id="rId2" state="hidden"/>`)
	// one inch, counted in digits of the default font
	present(t, parts, "xl/worksheets/sheet1.xml", `<col min="1" max="2" width="12.9730" customWidth="1"/>`)
	// a quarter of an inch is 18 points
	present(t, parts, "xl/worksheets/sheet1.xml", `<row r="1" ht="18" customHeight="1">`)
	// an optimal row keeps the height the file gives, also without a cell of its own
	present(t, parts, "xl/worksheets/sheet1.xml", `<row r="3" ht="36" customHeight="1">`)
	present(t, parts, "xl/worksheets/sheet1.xml", `<mergeCell ref="A2:B3"/>`)
	// the print area and the repeated title rows
	present(t, parts, "xl/workbook.xml", `<definedName name="_xlnm.Print_Area" localSheetId="0">'A B C'!$A$1:$B$2</definedName>`)
	present(t, parts, "xl/workbook.xml", `<definedName name="_xlnm.Print_Titles" localSheetId="0">'A B C'!$1:$1</definedName>`)
	// the break before the fourth row is a break after the third
	present(t, parts, "xl/worksheets/sheet1.xml", `<brk id="3" max="16383" man="1"/>`)
	// the million hidden columns of the repeated tail are not written
	if strings.Contains(parts["xl/worksheets/sheet1.xml"], `<c r="C`) {
		t.Errorf("the empty tail was written:\n%s", parts["xl/worksheets/sheet1.xml"])
	}
}

func TestToXlsxPrinting(t *testing.T) {
	auto := `<style:style style:name="ta1" style:family="table" style:master-page-name="PM">
		<style:table-properties table:display="true"/></style:style>
	<style:style style:name="ce1" style:family="table-cell"><style:table-cell-properties fo:background-color="#cccccc"/></style:style>`
	in := ods(t, auto, `<table:table table:name="S" table:style-name="ta1"><table:table-row>
		<table:table-cell table:style-name="ce1" office:value-type="string"><text:p>x</text:p></table:table-cell>
	</table:table-row></table:table>`)
	// the page layout and the master page live in styles.xml
	book := zipOf(t, map[string]string{
		"content.xml": partsOf(t, in, "content.xml"),
		"styles.xml": `<?xml version="1.0"?><office:document-styles ` + odfNS + ` office:version="1.3">
			<office:styles/><office:automatic-styles>
			<style:page-layout style:name="PL"><style:page-layout-properties fo:page-width="8.27in" fo:page-height="11.69in"
				style:print-orientation="landscape" fo:margin-top="1in" fo:margin-bottom="0.5in" fo:margin-left="0.75in"
				fo:margin-right="0.75in" style:scale-to-X="1" style:print-page-order="ltr" style:print="grid headers"
				style:table-centering="both" style:first-page-number="7">
				</style:page-layout-properties>
				<style:header-style><style:header-footer-properties fo:min-height="0.4in" fo:margin-bottom="0.1in"/></style:header-style>
				<style:footer-style><style:header-footer-properties fo:min-height="0.3in" fo:margin-top="0.1in"/></style:footer-style>
			</style:page-layout></office:automatic-styles>
			<office:master-styles>
			<style:master-page style:name="PM" style:page-layout-name="PL">
				<style:header><style:region-left><text:p><text:sheet-name>?</text:sheet-name></text:p></style:region-left>
					<style:region-right><text:p>Page <text:page-number>1</text:page-number>/<text:page-count>9</text:page-count></text:p></style:region-right></style:header>
				<style:footer><text:p>foot</text:p></style:footer>
				<style:header-first style:display="false"/>
			</style:master-page></office:master-styles></office:document-styles>`,
	})
	parts := convert(t, book)
	sheet := parts["xl/worksheets/sheet1.xml"]
	// A4 landscape, centered, with grid and headings, fit to one page wide
	for _, want := range []string{
		`paperSize="9"`, `orientation="landscape"`, `fitToWidth="1" fitToHeight="0"`,
		`gridLines="1"`, `headings="1"`, `horizontalCentered="1"`, `verticalCentered="1"`,
		`pageOrder="overThenDown"`, `firstPageNumber="7"`, `<pageSetUpPr fitToPage="1"/>`,
		`left="0.75" right="0.75" top="1.4" bottom="0.8"`,
	} {
		present(t, parts, "xl/worksheets/sheet1.xml", want)
	}
	// the header stands at the margin, and the cells below its 0.4in; the same at the bottom
	present(t, parts, "xl/worksheets/sheet1.xml", `header="1" footer="0.5"`)
	present(t, parts, "xl/worksheets/sheet1.xml", `<oddHeader>&amp;L&amp;A&amp;RPage &amp;P/&amp;N</oddHeader>`)
	present(t, parts, "xl/worksheets/sheet1.xml", `<oddFooter>&amp;Cfoot</oddFooter>`)
	if strings.Contains(sheet, `differentFirst`) {
		t.Errorf("a hidden first header must not be marked:\n%s", sheet)
	}
}

// partsOf gives one part of an ods that a test made.
func partsOf(t *testing.T, book []byte, name string) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if _, err := b.ReadFrom(r); err != nil {
			t.Fatal(err)
		}
		r.Close()
		return b.String()
	}
	t.Fatalf("no part %s", name)
	return ""
}

func TestToXlsxPassword(t *testing.T) {
	book := zipOf(t, map[string]string{
		"META-INF/manifest.xml": `<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0">` +
			`<manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml">` +
			`<manifest:encryption-data manifest:checksum-type="SHA1/1K" manifest:checksum="x"/></manifest:file-entry></manifest:manifest>`,
		"content.xml": `<office:document-content ` + odfNS + `><office:body><office:spreadsheet/></office:body></office:document-content>`,
	})
	if _, err := ToXlsx(book); !errors.Is(err, ErrPassword) {
		t.Errorf("got %v, want ErrPassword", err)
	}
}

func TestToXlsxBroken(t *testing.T) {
	for name, in := range map[string][]byte{
		"not a zip":  []byte("hello"),
		"empty":      nil,
		"no content": zipOf(t, map[string]string{"styles.xml": "<a/>"}),
		"bad content": zipOf(t, map[string]string{
			"content.xml": `<office:document-content ` + odfNS + `><office:body><office:spreadsheet><table:table>`,
		}),
	} {
		if _, err := ToXlsx(in); !errors.Is(err, ooxml.ErrBroken) {
			t.Errorf("%s: got %v, want ErrBroken", name, err)
		}
	}
}

// TestToXlsxXML checks every part of the result by itself: each parses, each
// relationship points at a part that is there, and the content types cover
// what is written.
func TestToXlsxXML(t *testing.T) {
	auto := `<number:number-style style:name="N1"><number:number number:decimal-places="2"/></number:number-style>
		<style:style style:name="ce1" style:family="table-cell" style:data-style-name="N1">
			<style:table-cell-properties fo:background-color="#010203"/><style:text-properties fo:font-weight="bold"/>
		</style:style>
		<style:page-layout style:name="PL"><style:page-layout-properties fo:page-width="8.5in" fo:page-height="11in"/></style:page-layout>
		<style:master-page style:name="PM" style:page-layout-name="PL"><style:header><text:p>h</text:p></style:header></style:master-page>`
	in := ods(t, auto, `<table:table table:name="One"><table:table-row>
		<table:table-cell table:style-name="ce1" office:value-type="float" office:value="2"><text:p>2.00</text:p></table:table-cell>
		<table:table-cell office:value-type="string"><text:p>text</text:p></table:table-cell>
	</table:table-row></table:table>
	<table:table table:name="Two"><table:table-row><table:table-cell office:value-type="string"><text:p>z</text:p></table:table-cell></table:table-row></table:table>`)
	parts := convert(t, in)
	for name, text := range parts {
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		d := xml.NewDecoder(strings.NewReader(text))
		d.Strict = true
		for {
			if _, err := d.Token(); err != nil {
				if err.Error() != "EOF" {
					t.Errorf("%s does not parse: %v", name, err)
				}
				break
			}
		}
	}
	// every relationship target is a part that exists
	relsRe := regexp.MustCompile(`Target="([^"]+)"`)
	for name, text := range parts {
		at := strings.Index(name, "_rels/")
		if !strings.HasSuffix(name, ".rels") || at < 0 {
			continue
		}
		dir := name[:at]
		for _, m := range relsRe.FindAllStringSubmatch(text, -1) {
			if !strings.Contains(dir+m[1], "/") {
				continue
			}
			if _, ok := parts[dir+m[1]]; !ok {
				t.Errorf("%s points at %s, which is not there", name, dir+m[1])
			}
		}
	}
	for _, want := range []string{"xl/workbook.xml", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if _, ok := parts[want]; !ok {
			t.Errorf("no %s", want)
		}
	}
	// the content types name every sheet
	ct := parts["[Content_Types].xml"]
	if !strings.Contains(ct, "/xl/worksheets/sheet2.xml") || !strings.Contains(ct, "spreadsheetml.sheet.main") {
		t.Errorf("the content types are incomplete:\n%s", ct)
	}
}

// TestRepeatedAndColumnStyle checks a value that fills several columns at the
// end of a row, text without a type, and cells that take the look of their column.
func TestRepeatedAndColumnStyle(t *testing.T) {
	auto := `<style:style style:name="bold" style:family="table-cell"><style:text-properties fo:font-weight="bold"/></style:style>`
	in := ods(t, auto, `<table:table table:name="S">
		<table:table-column table:number-columns-repeated="3"/><table:table-column table:default-cell-style-name="bold"/>
		<table:table-row><table:table-cell office:value-type="float" office:value="7" table:number-columns-repeated="4"/></table:table-row>
		<table:table-row><table:table-cell/><table:table-cell table:number-columns-repeated="3"><text:p>x</text:p></table:table-cell></table:table-row>
	</table:table>`)
	parts := convert(t, in)
	for cell, want := range map[string]string{"A1": "7", "D1": "7", "B2": "x", "D2": "x"} {
		if got := value(t, parts, cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
	sheet := parts["xl/worksheets/sheet1.xml"]
	if !strings.Contains(sheet, `r="C1" s="0"`) || !strings.Contains(sheet, `r="D1" s="1"`) {
		t.Errorf("only column D is bold\n%s", sheet)
	}
}
