package odtdocx

import "testing"

// Turned, moved, grouped and dashed drawings keep their place and their looks.
func TestDrawingPlaces(t *testing.T) {
	auto := `<style:style style:name="g" style:family="graphic"><style:graphic-properties draw:stroke="dash" svg:stroke-width="2pt" draw:marker-start="A" draw:marker-end="A" draw:auto-grow-height="true" draw:textarea-vertical-align="middle" style:wrap="run-through"/></style:style>`
	b := shapeDoc(t, one(t, auto,
		`<text:p><draw:rect draw:style-name="g" text:anchor-type="paragraph" svg:width="1in" svg:height="0.5in" draw:transform="rotate (1.5707963) translate (2in 1in)"><text:p>turned</text:p></draw:rect>`+
			`<draw:g text:anchor-type="paragraph"><draw:line draw:style-name="g" svg:x1="1in" svg:y1="0in" svg:x2="0in" svg:y2="1in"/>`+
			`<draw:circle draw:style-name="g" svg:x="1in" svg:y="1in" svg:width="1in" svg:height="1in"/></draw:g></text:p>`))
	for _, s := range []string{`rot="16200000"`, `flipH="1"`, `<a:prstDash val="dash"/>`, `<a:headEnd type="triangle"`, `<a:tailEnd type="triangle"`, `prst="ellipse"`, `>turned<`, `<wp:wrapNone/>`} {
		want(t, b, s)
	}
}

// A group in a line keeps its room, and a turned or unknown drawing its place.
func TestGroupInALine(t *testing.T) {
	b := shapeDoc(t, one(t, "",
		`<text:p>a<draw:g text:anchor-type="as-char"><desc/><draw:rect svg:x="0in" svg:y="0in" svg:width="2in" svg:height="1in" draw:transform="rotate (0.5) translate (1in, 1in) rotate (x)"/>`+
			`<draw:frame svg:width="1in" svg:height="1in"><draw:text-box><text:p>boxed</text:p></draw:text-box></draw:frame></draw:g>b</text:p>`+
			`<text:p><draw:frame text:anchor-type="paragraph" svg:width="1in" svg:height="1in"><draw:object xlink:href="./none"/></draw:frame></text:p>`))
	for _, s := range []string{`>boxed<`, `rot="`, `<a:noFill/>`} {
		want(t, b, s)
	}
}

// Letters of East Asia that have their own size are written apart, and
// right-to-left letters turn their run.
func TestMixedScripts(t *testing.T) {
	auto := `<style:style style:name="t" style:family="text"><style:text-properties fo:font-size="10pt" style:font-size-asian="14pt"/></style:style>`
	b := shapeDoc(t, one(t, auto, `<text:p><text:span text:style-name="t">ab漢字cd漢</text:span> שלום</text:p>`))
	for _, s := range []string{`>ab<`, `>漢字<`, `>cd<`, `w:val="28"`, `w:val="20"`, `<w:rtl/>`} {
		want(t, b, s)
	}
}
