package odtdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"strings"
	"testing"
)

// The reader keeps the prefixes of the file as they are written and never
// looks at the namespaces, so the small parts of a test need no xmlns.
const (
	defParagraph = `<style:default-style style:family="paragraph"><style:paragraph-properties/><style:text-properties style:font-name="Liberation Serif" fo:font-size="10pt"/></style:default-style>`
	pageA4       = `<style:page-layout style:name="Mpm1"><style:page-layout-properties fo:page-width="8.2681in" fo:page-height="11.6929in" fo:margin-top="0.3937in" fo:margin-bottom="0.3937in" fo:margin-left="0.9846in" fo:margin-right="0.7874in"/></style:page-layout>`
	masterA4     = `<style:master-page style:name="Standard" style:page-layout-name="Mpm1"/>`
	onePixelPNG  = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
		"\x00\x00\x00\nIDATx\x9cc\x00\x01\x00\x00\x05\x00\x01\r\n-\xb4\x00\x00\x00\x00IEND\xaeB`\x82"
)

func docStyles(common, auto string) string {
	return `<office:document-styles><office:styles>` + defParagraph + common + `</office:styles>` +
		`<office:automatic-styles>` + pageA4 + auto + `</office:automatic-styles>` +
		`<office:master-styles>` + masterA4 + `</office:master-styles></office:document-styles>`
}

func docContent(auto, body string) string {
	return `<office:document-content><office:automatic-styles>` + auto + `</office:automatic-styles>` +
		`<office:body><office:text>` + body + `</office:text></office:body></office:document-content>`
}

// buildOdt packs a small .odt. Anything not given has a plain value.
func buildOdt(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	all := map[string]string{
		"mimetype":              "application/vnd.oasis.opendocument.text",
		"META-INF/manifest.xml": `<manifest/>`,
		"styles.xml":            docStyles("", ""),
		"content.xml":           docContent("", `<text:p>hi</text:p>`),
	}
	for name, data := range parts {
		all[name] = data
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range all {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// one builds a file whose content and styles carry only what a test needs.
func one(t *testing.T, auto, body string) []byte {
	t.Helper()
	return buildOdt(t, map[string]string{
		"content.xml": docContent(auto, body),
	})
}

// unzip gives the parts of the result.
func unzip(t *testing.T, docx []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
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

// body gives the content of w:body of the result.
func body(t *testing.T, docx []byte) string {
	t.Helper()
	doc := unzip(t, docx)["word/document.xml"]
	i := strings.Index(doc, "<w:body>")
	j := strings.LastIndex(doc, "</w:body>")
	if i < 0 || j < i {
		t.Fatalf("no body in %s", doc)
	}
	return doc[i+len("<w:body>") : j]
}

// want fails with the part that is missing.
func want(t *testing.T, got, sub string) {
	t.Helper()
	if !strings.Contains(got, sub) {
		t.Errorf("missing %q in\n%s", sub, got)
	}
}

func wantNot(t *testing.T, got, sub string) {
	t.Helper()
	if strings.Contains(got, sub) {
		t.Errorf("%q should not be there in\n%s", sub, got)
	}
}

// convert runs the converter without its recover, so that a panic fails the
// test instead of becoming ErrBroken.
func convert(t *testing.T, file []byte) ([]byte, error) {
	t.Helper()
	return toDocx(file)
}

func TestParagraphWithSpans(t *testing.T) {
	odt := one(t,
		`<style:style style:name="T1" style:family="text"><style:text-properties fo:font-weight="bold" fo:font-size="140%"/></style:style>`,
		`<text:p>a<text:span text:style-name="T1">bold</text:span><text:tab/><text:s text:c="3"/>x<text:line-break/>y</text:p>`)
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	// The default is 10 pt of Liberation Serif, so 140% is 14 pt, which Word
	// counts in half points: 28. Bold is w:b, then the text itself.
	want(t, got, `<w:r><w:rPr><w:rFonts w:ascii="Liberation Serif" w:hAnsi="Liberation Serif" w:cs="Liberation Serif"/>`+
		`<w:b/><w:bCs/><w:sz w:val="28"/><w:szCs w:val="28"/></w:rPr><w:t xml:space="preserve">bold</w:t></w:r>`)
	want(t, got, "<w:tab/>")
	want(t, got, "<w:br/>")
	// text:s asks for three spaces that must not be folded away.
	want(t, got, `<w:t xml:space="preserve">   x</w:t>`)
	// The paragraph mark keeps the default look, so an empty line has a height.
	want(t, got, `<w:rPr><w:rFonts w:ascii="Liberation Serif" w:hAnsi="Liberation Serif" w:cs="Liberation Serif"/>`+
		`<w:sz w:val="20"/><w:szCs w:val="20"/></w:rPr>`)
}

func TestWhiteSpaceFolds(t *testing.T) {
	odt := one(t, "", "<text:p>  a \t b  </text:p>")
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	want(t, body(t, docx), `<w:t xml:space="preserve">a b</w:t>`)
}

func TestStyleChain(t *testing.T) {
	styles := `<style:style style:name="Base" style:family="paragraph"><style:text-properties fo:font-weight="bold" fo:font-size="12pt"/></style:style>` +
		`<style:style style:name="Mid" style:family="paragraph" style:parent-style-name="Base"/>` +
		`<style:style style:name="Top" style:family="paragraph" style:parent-style-name="Mid"><style:text-properties fo:font-style="italic" fo:font-size="150%"/></style:style>`
	odt := buildOdt(t, map[string]string{
		"styles.xml":  docStyles(styles, ""),
		"content.xml": docContent("", `<text:p text:style-name="Top">x</text:p>`),
	})
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	// Bold from Base, italic from Top, and 150% of 12 pt is 18 pt, so 36.
	want(t, body(t, docx), "<w:b/><w:bCs/><w:i/><w:iCs/>")
	want(t, body(t, docx), `<w:sz w:val="36"/>`)
}

func TestStyleLoopStops(t *testing.T) {
	styles := `<style:style style:name="A" style:family="paragraph" style:parent-style-name="B"><style:text-properties fo:font-weight="bold"/></style:style>` +
		`<style:style style:name="B" style:family="paragraph" style:parent-style-name="A"/>`
	odt := buildOdt(t, map[string]string{
		"styles.xml":  docStyles(styles, ""),
		"content.xml": docContent("", `<text:p text:style-name="A">x</text:p>`),
	})
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatalf("a loop of parents must be cut, not fail: %v", err)
	}
	want(t, body(t, docx), "<w:b/>")
}

func TestParagraphLooks(t *testing.T) {
	auto := `<style:style style:name="P" style:family="paragraph"><style:paragraph-properties fo:text-align="center"` +
		` fo:margin-left="1in" fo:margin-right="0.5in" fo:text-indent="-0.25in"` +
		` fo:margin-top="0.1in" fo:margin-bottom="0.2in" fo:line-height="150%"` +
		` fo:keep-with-next="always" fo:break-before="page" fo:background-color="#eeddcc"` +
		` fo:border="0.5pt solid #ff0000">` +
		`<style:tab-stops><style:tab-stop style:position="2in" style:type="right" style:leader-style="dotted"/></style:tab-stops>` +
		`</style:paragraph-properties></style:style>`
	odt := one(t, auto, `<text:p/><text:p text:style-name="P">x</text:p>`)
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	want(t, got, "<w:keepNext/>")
	want(t, got, "<w:pageBreakBefore/>")
	// 0.5 pt is four eighths of a point, the unit of a border.
	want(t, got, `<w:pBdr><w:top w:val="single" w:sz="4" w:space="0" w:color="FF0000"/>`+
		`<w:right w:val="single" w:sz="4" w:space="0" w:color="FF0000"/>`+
		`<w:bottom w:val="single" w:sz="4" w:space="0" w:color="FF0000"/>`+
		`<w:left w:val="single" w:sz="4" w:space="0" w:color="FF0000"/></w:pBdr>`)
	want(t, got, `<w:shd w:val="clear" w:color="auto" w:fill="EEDDCC"/>`)
	want(t, got, `<w:tab w:val="right" w:leader="dot" w:pos="2880"/>`)
	// 0.1 in of space before is 144 twips, 0.2 in is 288; 150% of a line is 360.
	want(t, got, `<w:spacing w:before="144" w:after="288" w:line="360" w:lineRule="auto"/>`)
	// 1 in of indent is 1440 twips, and a negative first line hangs by 360.
	want(t, got, `<w:ind w:left="1450" w:right="730" w:hanging="360"/>`)
	want(t, got, `<w:jc w:val="center"/>`)
}

func TestListMarks(t *testing.T) {
	lists := `<text:list-style style:name="L1">` +
		`<text:list-level-style-number text:level="1" style:num-suffix="." style:num-format="1">` +
		`<style:list-level-properties><style:list-level-label-alignment fo:margin-left="0.5in" fo:text-indent="-0.25in"/></style:list-level-properties>` +
		`</text:list-level-style-number>` +
		`<text:list-level-style-number text:level="2" style:num-suffix=")" style:num-format="a">` +
		`<style:list-level-properties><style:list-level-label-alignment fo:margin-left="1in" fo:text-indent="-0.5in"/></style:list-level-properties>` +
		`</text:list-level-style-number></text:list-style>`
	odt := buildOdt(t, map[string]string{
		"styles.xml": docStyles(lists, ""),
		"content.xml": docContent("", `<text:list text:style-name="L1">`+
			`<text:list-item><text:p>one</text:p><text:list text:style-name="L1">`+
			`<text:list-item><text:p>sub</text:p></text:list-item></text:list></text:list-item>`+
			`<text:list-item><text:p>two</text:p></text:list-item></text:list>`),
	})
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	// 0.5 in of indent is 720 twips, a hanging of 0.25 in is 360.
	want(t, got, `<w:ind w:left="720" w:hanging="360"/>`)
	want(t, got, `<w:t xml:space="preserve">1.</w:t>`)
	// The second level counts letters and is one inch in, hanging by half.
	want(t, got, `<w:ind w:left="1440" w:hanging="720"/>`)
	want(t, got, `<w:t xml:space="preserve">a)</w:t>`)
	// The second item of the outer list counts on.
	want(t, got, `<w:t xml:space="preserve">2.</w:t>`)
}

func TestTable(t *testing.T) {
	auto := `<style:style style:name="T" style:family="table"><style:table-properties style:width="4in" table:align="center"/></style:style>` +
		`<style:style style:name="T.A" style:family="table-column"><style:table-column-properties style:column-width="2in"/></style:style>` +
		`<style:style style:name="T.H" style:family="table-row"><style:table-row-properties style:min-row-height="0.3in" fo:keep-together="always"/></style:style>` +
		`<style:style style:name="T.C" style:family="table-cell"><style:table-cell-properties fo:background-color="#d9e2f3"` +
		` fo:border="0.5pt solid #000000" fo:padding-left="0.1in" style:vertical-align="middle"/></style:style>`
	table := `<table:table table:style-name="T">` +
		`<table:table-column table:style-name="T.A" table:number-columns-repeated="2"/>` +
		`<table:table-header-rows><table:table-row table:style-name="T.H">` +
		`<table:table-cell table:style-name="T.C" table:number-columns-spanned="2"><text:p>head</text:p></table:table-cell>` +
		`</table:table-row></table:table-header-rows>` +
		`<table:table-row><table:table-cell table:style-name="T.C" table:number-rows-spanned="2"><text:p>a</text:p></table:table-cell>` +
		`<table:table-cell><text:p>b</text:p></table:table-cell></table:table-row>` +
		`<table:table-row><table:covered-table-cell/><table:table-cell><text:p/></table:table-cell>` +
		`</table:table-row></table:table>`
	odt := one(t, auto, table)
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	// Four inches of table and two of two inches of column, in twips.
	want(t, got, `<w:tblW w:w="5760" w:type="dxa"/>`)
	want(t, got, `<w:tblGrid><w:gridCol w:w="2880"/><w:gridCol w:w="2880"/></w:tblGrid>`)
	want(t, got, `<w:jc w:val="center"/>`)
	// 0.3 in of least height is 432 twips.
	want(t, got, `<w:trHeight w:val="432" w:hRule="atLeast"/>`)
	want(t, got, `<w:tblHeader/>`)
	want(t, got, `<w:cantSplit/>`)
	want(t, got, `<w:gridSpan w:val="2"/>`)
	// The cell of the second row reaches into the third, which covers it.
	want(t, got, `<w:vMerge w:val="restart"/>`)
	want(t, got, `<w:vMerge/>`)
	want(t, got, `<w:shd w:val="clear" w:color="auto" w:fill="D9E2F3"/>`)
	want(t, got, `<w:vAlign w:val="center"/>`)
	// 0.1 in of padding is 144 twips.
	want(t, got, `<w:left w:w="144" w:type="dxa"/></w:tcMar>`)
	// Every cell needs a paragraph, even an empty one.
	want(t, got, "<w:p/>")
}

func TestPageHeaderFooterAndNote(t *testing.T) {
	layout := `<style:page-layout style:name="Mpm1"><style:page-layout-properties fo:page-width="8.5in" fo:page-height="11in"` +
		` fo:margin-top="1in" fo:margin-bottom="1in" fo:margin-left="1in" fo:margin-right="1in">` +
		`<style:columns fo:column-count="1"/></style:page-layout-properties>` +
		`<style:header-style><style:header-footer-properties fo:min-height="0.5in"/></style:header-style>` +
		`<style:footer-style><style:header-footer-properties fo:min-height="0.25in"/></style:footer-style></style:page-layout>`
	master := `<style:master-page style:name="Standard" style:page-layout-name="Mpm1">` +
		`<style:header><text:p>Head</text:p></style:header>` +
		`<style:footer><text:p>Page <text:page-number>1</text:page-number></text:p></style:footer></style:master-page>`
	styles := `<office:document-styles><office:styles>` + defParagraph + `</office:styles>` +
		`<office:automatic-styles>` + layout + `</office:automatic-styles>` +
		`<office:master-styles>` + master + `</office:master-styles></office:document-styles>`
	text := `<text:p>text<text:note text:id="n1" text:note-class="footnote">` +
		`<text:note-citation>1</text:note-citation><text:note-body><text:p>the note</text:p></text:note-body>` +
		`</text:note></text:p>`
	odt := buildOdt(t, map[string]string{"styles.xml": styles, "content.xml": docContent("", text)})
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, docx)
	doc := parts["word/document.xml"]
	// 8.5 by 11 inches in twips.
	want(t, doc, `<w:pgSz w:w="12240" w:h="15840"/>`)
	// The header takes its own room above the text, so the text starts at
	// 1 in plus 0.5 in = 2160 twips, and the footer is 1 in plus 0.25 in.
	want(t, doc, `w:top="2160"`)
	want(t, doc, `w:bottom="1800"`)
	want(t, doc, `w:header="1440"`)
	want(t, doc, `w:footer="1440"`)
	want(t, doc, `<w:headerReference w:type="default" r:id="rId1"/>`)
	want(t, parts["word/header1.xml"], "Head")
	want(t, parts["word/footer2.xml"], `<w:instrText xml:space="preserve"> PAGE </w:instrText>`)
	// The note is marked in the text and written apart.
	want(t, doc, `<w:footnoteReference w:id="1"/>`)
	want(t, parts["word/footnotes.xml"], "<w:footnote w:id=\"1\">")
	want(t, parts["word/footnotes.xml"], "the note")
}

func TestPicture(t *testing.T) {
	frame := `<text:p><draw:frame text:anchor-type="as-char" svg:width="2in" svg:height="1in">` +
		`<draw:image xlink:href="Pictures/a.png"/></draw:frame></text:p>`
	odt := buildOdt(t, map[string]string{
		"content.xml":    docContent("", frame),
		"Pictures/a.png": onePixelPNG,
	})
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, docx)
	if parts["word/media/image1.png"] != onePixelPNG {
		t.Fatal("the picture is not in the result")
	}
	want(t, parts["word/document.xml"], "r:embed=\"rId1\"")
	// Two inches is 1828800 EMU and one inch is 914400.
	want(t, parts["word/document.xml"], `<wp:extent cx="1828800" cy="914400"/>`)
	want(t, parts["word/_rels/document.xml.rels"], `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image1.png"/>`)
}

func TestShapeText(t *testing.T) {
	shape := `<text:p><draw:custom-shape draw:type="rectangle" text:anchor-type="as-char" svg:width="1in" svg:height="1in">` +
		`<text:p>inside</text:p></draw:custom-shape></text:p>`
	odt := one(t, "", shape)
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	want(t, got, `<wps:txbx><w:txbxContent>`)
	want(t, got, "inside")
	want(t, got, `<a:prstGeom prst="rect">`)
}

func TestEscape(t *testing.T) {
	odt := one(t, "", "<text:p>&lt;a &amp; b&gt; \"q\"</text:p>")
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	want(t, body(t, docx), "&lt;a &amp; b&gt; &quot;q&quot;")
}

func TestPassword(t *testing.T) {
	odt := buildOdt(t, map[string]string{
		"META-INF/manifest.xml": `<manifest><file-entry full-path="content.xml">` +
			`<encryption-data checksum-type="SHA1"/></file-entry></manifest>`,
	})
	if _, err := convert(t, odt); !errors.Is(err, ErrPassword) {
		t.Fatalf("want ErrPassword, got %v", err)
	}
}

func TestHiddenTextAndChangesAreLeftOut(t *testing.T) {
	auto := `<style:style style:name="H" style:family="text"><style:text-properties text:display="none"/></style:style>`
	odt := one(t, auto, `<text:p>a<text:span text:style-name="H">gone</text:span>`+
		`<text:tracked-changes><text:changed-region text:id="c1"><text:deletion><text:p>old</text:p></text:deletion></text:changed-region></text:tracked-changes>b</text:p>`)
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	got := body(t, docx)
	wantNot(t, got, "gone")
	wantNot(t, got, "old")
	want(t, got, "b")
}

func TestEveryPartParses(t *testing.T) {
	odt, err := os.ReadFile("../../samples/in/thong-bao.odt")
	if err != nil {
		t.Skip("the sample is not here:", err)
	}
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, docx)
	for name, data := range parts {
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		d := xml.NewDecoder(strings.NewReader(data))
		for {
			_, err := d.Token()
			if err != nil {
				if err.Error() == "EOF" {
					break
				}
				t.Errorf("%s does not parse: %v", name, err)
				break
			}
		}
	}
	// Every relationship must lead to a part that is there.
	for name, data := range parts {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		stem := strings.TrimSuffix(name, ".rels")
		dir := strings.TrimSuffix(stem[:strings.LastIndexByte(stem, '/')+1], "_rels/")
		root, err := parsePart([]byte(data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, r := range root.kidsOf("Relationship") {
			target := r.a("Target")
			if r.a("TargetMode") == "External" {
				continue
			}
			full := dir + target
			if parts[full] == "" {
				t.Errorf("%s points at %s, which is not in the file", name, full)
			}
		}
	}
}

func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}
