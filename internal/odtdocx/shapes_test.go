package odtdocx

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// shapeDoc converts, checks that the document is XML and gives its body.
func shapeDoc(t *testing.T, odt []byte) string {
	t.Helper()
	docx, err := convert(t, odt)
	if err != nil {
		t.Fatal(err)
	}
	d := xml.NewDecoder(strings.NewReader(unzip(t, docx)["word/document.xml"]))
	for {
		if _, err := d.Token(); err == io.EOF {
			return body(t, docx)
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPolygonAndRotatedShapeKeepTheirWords(t *testing.T) {
	auto := `<style:style style:name="g" style:family="graphic"><style:graphic-properties draw:stroke="solid" svg:stroke-color="#ff0000"/></style:style>`
	b := shapeDoc(t, one(t, auto, `<text:p><draw:polygon draw:style-name="g" text:anchor-type="paragraph" svg:x="1in" svg:y="1in" svg:width="1in" svg:height="1in" svg:viewBox="0 0 100 100" draw:points="0,0 100,50 0,100"><text:p>tri</text:p></draw:polygon>`+
		`<draw:rect draw:style-name="g" text:anchor-type="paragraph" svg:width="2in" svg:height="1in" draw:transform="rotate (0.5) translate (1in 2in)"><text:p>turned</text:p></draw:rect></text:p>`))
	for _, s := range []string{`<a:custGeom>`, ` rot="`, `>tri<`, `>turned<`, `<wps:txbx><w:txbxContent>`} {
		want(t, b, s)
	}
	wantNot(t, b, "<p:")
}

func TestGroupIsOneDrawing(t *testing.T) {
	auto := `<style:style style:name="g" style:family="graphic"><style:graphic-properties draw:stroke="solid"/></style:style>`
	b := shapeDoc(t, one(t, auto, `<text:p><draw:g text:anchor-type="as-char">`+
		`<draw:line draw:style-name="g" svg:x1="0in" svg:y1="0in" svg:x2="1in" svg:y2="1in"/>`+
		`<draw:ellipse draw:style-name="g" svg:x="1in" svg:y="1in" svg:width="1in" svg:height="1in"><text:p>round</text:p></draw:ellipse></draw:g></text:p>`))
	for _, s := range []string{`<wp:inline`, `<wpg:wgp>`, `<a:chExt cx="1828800" cy="1828800"/>`, `>round<`} {
		want(t, b, s)
	}
}

func TestCheckBoxAndTextField(t *testing.T) {
	b := shapeDoc(t, one(t, "", `<office:forms><form:form><form:checkbox form:id="c1" form:label="agree" form:current-state="checked"/>`+
		`<form:text form:id="t1" form:current-value="Ha Noi"/></form:form></office:forms>`+
		`<text:p><draw:control draw:control="c1" text:anchor-type="as-char" svg:width="1in" svg:height="0.2in"/>`+
		`<draw:control draw:control="t1" text:anchor-type="as-char" svg:width="1in" svg:height="0.2in"/></text:p>`))
	want(t, b, "☑ agree")
	want(t, b, "Ha Noi")
}

func TestHostileOutlines(t *testing.T) {
	many := strings.Repeat("1,1 ", 100_000)
	for _, points := range []string{"", "NaN,NaN 1e308,1e308 -1e308,0", many} {
		for _, box := range []string{"", "NaN NaN NaN NaN", "0 0 1e308 1e308", "0 0 0 0"} {
			shape := `<text:p><draw:polygon text:anchor-type="paragraph" svg:x="1e308cm" svg:width="1in" svg:height="1in" draw:transform="rotate (NaN) translate (1e308cm)" svg:viewBox="` + box + `" draw:points="` + points + `"><text:p>x</text:p></draw:polygon>` +
				`<draw:path text:anchor-type="paragraph" svg:width="1in" svg:height="1in" svg:viewBox="` + box + `" svg:d="M ` + points + `"/></text:p>`
			b := shapeDoc(t, one(t, "", shape))
			wantNot(t, b, "NaN")
			wantNot(t, b, "Inf")
		}
	}
}

func TestPictureInAGroup(t *testing.T) {
	odt := buildOdt(t, map[string]string{
		"Pictures/a.png": onePixelPNG,
		"content.xml": docContent("", `<text:p><draw:g text:anchor-type="paragraph">`+
			`<draw:frame svg:width="1in" svg:height="1in"><draw:image xlink:href="Pictures/a.png"/></draw:frame>`+
			`<draw:frame svg:x="1in" svg:width="1in" svg:height="1in"><draw:image xlink:href="Pictures/a.png"/></draw:frame></draw:g></text:p>`),
	})
	b := shapeDoc(t, odt)
	want(t, b, `<wpg:wgp>`)
	want(t, b, `<pic:pic><pic:nvPicPr>`)
	wantNot(t, b, `r:embed=""`)
	wantNot(t, b, "<p:")
}
