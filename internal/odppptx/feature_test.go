package odppptx

import (
	"strings"
	"testing"
)

// Every value here is worked out by hand from the file that the test builds and
// from what the part of the result has to say.

// solid is a graphic style of the colour given, with no stroke.
func solid(name, colour string) string {
	return `<style:style style:name="` + name + `" style:family="graphic">` +
		`<style:graphic-properties draw:fill="solid" draw:fill-color="` + colour + `" draw:stroke="none"/>` +
		`</style:style>`
}

// frame is a text frame of the tests.
func frame(attrs, text string) string {
	return `<draw:frame svg:x="0in" svg:y="0in" svg:width="4in" svg:height="1in"` + attrs + `>` +
		`<draw:text-box>` + text + `</draw:text-box></draw:frame>`
}

func TestTextInFrame(t *testing.T) {
	f := newFile().page("", `<draw:frame svg:x="1in" svg:y="1in" svg:width="4in" svg:height="1in">`+
		`<draw:text-box><text:p>Hello</text:p></draw:text-box></draw:frame>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:off x="914400" y="914400"/><a:ext cx="3657600" cy="914400"/>`)
	want(t, s, `<a:t>Hello</a:t>`)
	want(t, s, `sz="1200"`)
	not(t, s, ` b="1"`)
}

func TestRunLook(t *testing.T) {
	f := newFile()
	f.fonts = `<style:font-face style:name="F1" svg:font-family="Arial"/>`
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="solid" draw:fill-color="#112233"/>` +
		`<style:text-properties fo:font-size="18pt" fo:font-weight="bold" fo:font-style="italic"` +
		` fo:color="#ff0000" style:font-name="F1" style:text-underline-style="solid"/>` +
		`</style:style>`
	f.page("", frame(` draw:style-name="G"`, `<text:p>Hi</text:p>`))
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `sz="1800"`)
	want(t, s, ` b="1"`)
	want(t, s, ` i="1"`)
	want(t, s, ` u="sng"`)
	want(t, s, `<a:srgbClr val="FF0000"/>`)
	want(t, s, `<a:latin typeface="Arial"/>`)
	want(t, s, `<a:srgbClr val="112233"/>`)
}

func TestTextIsEscaped(t *testing.T) {
	f := newFile().page("", frame("", `<text:p>a&lt;b &amp; c "d"</text:p>`))
	want(t, convert(t, f.zip(t)).slide(1), `<a:t>a&lt;b &amp; c &quot;d&quot;</a:t>`)
}

func TestParagraphStyle(t *testing.T) {
	f := newFile()
	f.autoC = `<style:style style:name="P" style:family="paragraph">` +
		`<style:paragraph-properties fo:text-align="center" fo:margin-top="6pt"/>` +
		`<style:text-properties fo:font-size="9pt"/></style:style>`
	f.page("", frame("", `<text:p text:style-name="P">x</text:p>`))
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `algn="ctr"`)
	want(t, s, `<a:spcBef><a:spcPts val="600"/></a:spcBef>`)
	want(t, s, `sz="900"`)
}

func TestBulletList(t *testing.T) {
	f := newFile()
	f.autoC = `<text:list-style style:name="L1">` +
		`<text:list-level-style-bullet text:level="1" text:bullet-char="•">` +
		`<style:list-level-properties text:space-before="0.25in" text:min-label-width="0.25in"/>` +
		`</text:list-level-style-bullet></text:list-style>`
	f.page("", frame("", `<text:list text:style-name="L1"><text:list-item><text:p>One</text:p>`+
		`</text:list-item></text:list>`))
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `marL="457200" indent="-228600"`)
	want(t, s, `<a:buChar char="•"/>`)
}

func TestNumberedList(t *testing.T) {
	f := newFile()
	f.autoC = `<text:list-style style:name="L1"><text:list-level-style-number text:level="1"` +
		` style:num-format="a" style:num-suffix=")"/></text:list-style>`
	f.page("", frame("", `<text:list text:style-name="L1"><text:list-item><text:p>One</text:p>`+
		`</text:list-item><text:list-item><text:p>Two</text:p></text:list-item></text:list>`))
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:buAutoNum type="alphaLcParenR"/>`)
	want(t, s, `<a:t>Two</a:t>`)
}

func TestWingdingsBullet(t *testing.T) {
	f := newFile()
	f.autoC = `<text:list-style style:name="L1"><text:list-level-style-bullet text:level="1"` +
		` text:bullet-char="&#xF0A7;"><style:list-level-properties/>` +
		`<style:text-properties fo:font-family="Wingdings"/>` +
		`</text:list-level-style-bullet></text:list-style>`
	f.page("", frame("", `<text:list text:style-name="L1"><text:list-item><text:p>One</text:p>`+
		`</text:list-item></text:list>`))
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:buFont typeface="Wingdings"/>`)
	want(t, s, `<a:buChar char="§"/>`)
}

func TestShapeOutlines(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#00ff00")
	f.page("", `<draw:rect draw:style-name="G" svg:width="2cm" svg:height="2cm" draw:corner-radius="0.2cm"/>`+
		`<draw:custom-shape draw:style-name="G" draw:type="ellipse" svg:width="2cm" svg:height="1cm"/>`+
		`<draw:custom-shape draw:style-name="G" draw:type="diamond" svg:width="1cm" svg:height="1cm"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val 10000"/>`+
		`</a:avLst></a:prstGeom>`)
	want(t, s, `<a:prstGeom prst="ellipse"><a:avLst/></a:prstGeom>`)
	want(t, s, `<a:prstGeom prst="diamond"><a:avLst/></a:prstGeom>`)
	want(t, s, `<a:ext cx="720000" cy="360000"/>`)
	want(t, s, `<a:solidFill><a:srgbClr val="00FF00"/></a:solidFill>`)
}

func TestShiftedShapeIsStillAPreset(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"`+
		` draw:transform="translate (1cm 2cm)"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:off x="360000" y="720000"/><a:ext cx="360000" cy="360000"/>`)
	want(t, s, `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`)
	not(t, s, `<a:custGeom>`)
}

// A shape turned by a quarter about its own top left corner keeps its size and
// turns about its middle, so that its text turns with it.
func TestTurnedShape(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="2in"`+
		` draw:transform="rotate (90deg)"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:xfrm rot="16200000"><a:off x="457200" y="-1371600"/><a:ext cx="914400" cy="1828800"/>`)
	want(t, s, `prst="rect"`)
}

// A leaning shape has no such words, and is drawn as points.
func TestLeaningShapeIsDrawnAsPoints(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"`+
		` draw:transform="skewX (45deg)"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:off x="-914400" y="0"/><a:ext cx="1828800" cy="914400"/>`)
	want(t, s, `<a:custGeom>`)
	want(t, s, `<a:moveTo><a:pt x="914400" y="0"/></a:moveTo>`)
	want(t, s, `<a:lnTo><a:pt x="1828800" y="0"/></a:lnTo>`)
}

func TestLine(t *testing.T) {
	f := newFile()
	f.autoC = `<style:style style:name="L" style:family="graphic">` +
		`<style:graphic-properties draw:stroke="solid" svg:stroke-width="2pt"` +
		` svg:stroke-color="#0000ff" draw:fill="none"/></style:style>`
	f.page("", `<draw:line draw:style-name="L" svg:x1="1in" svg:y1="1in" svg:x2="3in" svg:y2="2in"/>`+
		`<draw:line draw:style-name="L" svg:x1="3in" svg:y1="1in" svg:x2="1in" svg:y2="2in"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:prstGeom prst="line">`)
	want(t, s, `<a:off x="914400" y="914400"/><a:ext cx="1828800" cy="914400"/>`)
	want(t, s, `<a:ln w="25400"`)
	want(t, s, `<a:srgbClr val="0000FF"/>`)
	want(t, s, ` flipH="1"`)
}

func TestDashedLine(t *testing.T) {
	f := newFile()
	f.common = `<draw:stroke-dash draw:name="D" draw:dots1="1" draw:dots1-length="0.01in"` +
		` draw:distance="0.05in"/>`
	f.autoC = `<style:style style:name="L" style:family="graphic">` +
		`<style:graphic-properties draw:stroke="dash" draw:stroke-dash="D" svg:stroke-width="1pt"/>` +
		`</style:style>`
	f.page("", `<draw:line draw:style-name="L" svg:x1="0in" svg:y1="0in" svg:x2="1in" svg:y2="0in"/>`)
	want(t, convert(t, f.zip(t)).slide(1), `<a:prstDash val="sysDot"/>`)
}

func TestTable(t *testing.T) {
	f := newFile()
	f.autoC = `<style:style style:name="TC" style:family="table-cell">` +
		`<style:table-cell-properties fo:border="0.05pt solid #ff0000" fo:background-color="#00ff00"/>` +
		`</style:style><style:style style:name="TCO" style:family="table-column">` +
		`<style:table-column-properties style:column-width="2in"/></style:style>`
	f.page("", `<draw:frame svg:x="1in" svg:y="1in" svg:width="4in" svg:height="1in">`+
		`<table:table table:name="T"><table:table-column table:style-name="TCO"/>`+
		`<table:table-column table:style-name="TCO"/><table:table-row>`+
		`<table:table-cell table:style-name="TC"><text:p>a</text:p></table:table-cell>`+
		`<table:table-cell><text:p>b</text:p></table:table-cell></table:table-row>`+
		`<table:table-row><table:table-cell table:number-columns-spanned="2">`+
		`<text:p>wide</text:p></table:table-cell></table:table-row></table:table></draw:frame>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:tbl>`)
	want(t, s, `<a:gridCol w="1828800"/><a:gridCol w="1828800"/>`)
	want(t, s, `<a:tr h="457200">`)
	want(t, s, `<a:tc gridSpan="2">`)
	want(t, s, `<a:lnL w="635">`)
	want(t, s, `<a:srgbClr val="FF0000"/>`)
	want(t, s, `<a:t>wide</a:t>`)
}

func TestPicture(t *testing.T) {
	f := newFile()
	f.more = parts{"Pictures/p.png": "\x89PNG\r\n\x1a\n0123456789"}
	f.page("", `<draw:frame svg:x="0in" svg:y="0in" svg:width="1in" svg:height="1in">`+
		`<draw:image xlink:href="Pictures/p.png"/></draw:frame>`)
	r := convert(t, f.zip(t))
	want(t, r.slide(1), `<a:blip r:embed="rId1"/>`)
	want(t, r.part("ppt/slides/_rels/slide1.xml.rels"), `Target="../media/image1.png"`)
	if got := r.part("ppt/media/image1.png"); !strings.HasPrefix(got, "\x89PNG") {
		t.Fatalf("the media part is not the picture: %q", got)
	}
	want(t, r.part("[Content_Types].xml"), `Extension="png"`)
}

func TestPictureCrop(t *testing.T) {
	f := newFile()
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties fo:clip="rect(0.1in, 0in, 0.2in, 0in)"/></style:style>`
	f.more = parts{"Pictures/p.png": "\x89PNG\r\n\x1a\n0123456789"}
	f.page("", `<draw:frame draw:style-name="G" svg:x="0in" svg:y="0in" svg:width="1in"`+
		` svg:height="1in"><draw:image xlink:href="Pictures/p.png"/></draw:frame>`)
	want(t, convert(t, f.zip(t)).slide(1), `<a:srcRect t="10000" b="20000"/>`)
}

func TestPictureFill(t *testing.T) {
	f := newFile()
	f.common = `<draw:fill-image draw:name="I1" xlink:href="Pictures/p.png"/>`
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="bitmap" draw:fill-image-name="I1"/>` +
		`</style:style>`
	f.more = parts{"Pictures/p.png": "\x89PNG\r\n\x1a\n0123456789"}
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:blipFill><a:blip r:embed="rId1"/><a:stretch><a:fillRect/></a:stretch>`)
}

func TestHatchAndShadow(t *testing.T) {
	f := newFile()
	f.common = `<draw:hatch draw:name="H1" draw:color="#000000"/>`
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="hatch" draw:fill-hatch-name="H1"` +
		` draw:fill-hatch-solid="true" draw:fill-color="#ffffff" draw:shadow="visible"` +
		` draw:shadow-offset-x="0.1in" draw:shadow-offset-y="0.1in" draw:shadow-color="#000000"/>` +
		`</style:style>`
	f.page("", `<draw:rect draw:style-name="G" svg:x="1in" svg:y="1in" svg:width="1in"`+
		` svg:height="1in"/>`)
	s := convert(t, f.zip(t)).slide(1)
	// a quarter of the black of the hatch over the white behind it
	want(t, s, `<a:srgbClr val="BFBFBF"/>`)
	shade := strings.Index(s, `name="Shade 1"`)
	shape := strings.Index(s, `name="Shape 2"`)
	if shade < 0 || shape < shade {
		t.Fatalf("the shade is not behind the shape:\n%s", s)
	}
	want(t, s, `<a:off x="1005840" y="1005840"/>`)
}

func TestBackground(t *testing.T) {
	f := newFile()
	f.autoS = layout("PM", "10in", "7.5in") + `<style:style style:name="DP"` +
		` style:family="drawing-page"><style:drawing-page-properties draw:fill="solid"` +
		` draw:fill-color="#abcdef"/></style:style>`
	f.page(` draw:style-name="DP"`, "")
	want(t, convert(t, f.zip(t)).slide(1),
		`<p:bg><p:bgPr><a:solidFill><a:srgbClr val="ABCDEF"/></a:solidFill><a:effectLst/>`+
			`</p:bgPr></p:bg>`)
}

func TestGradedBackground(t *testing.T) {
	f := newFile()
	f.common = `<draw:gradient draw:name="G1" draw:style="linear" draw:start-color="#ff0000"` +
		` draw:end-color="#0000ff"/>`
	f.autoS = layout("PM", "10in", "7.5in") + `<style:style style:name="DP"` +
		` style:family="drawing-page"><style:drawing-page-properties draw:fill="gradient"` +
		` draw:fill-gradient-name="G1"/></style:style>`
	f.page(` draw:style-name="DP"`, "")
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:gradFill rotWithShape="0"><a:gsLst>`)
	want(t, s, `<a:gs pos="0"><a:srgbClr val="FF0000"/></a:gs>`)
	want(t, s, `<a:gs pos="100000"><a:srgbClr val="0000FF"/></a:gs>`)
}

func TestMasterObjectUnderThePage(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.masters = `<style:master-page style:name="Master" style:page-layout-name="PM">` +
		`<draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"/>` +
		`</style:master-page>`
	f.page("", `<draw:rect draw:style-name="G" svg:width="2cm" svg:height="2cm"/>`)
	s := convert(t, f.zip(t)).slide(1)
	behind, front := strings.Index(s, `cx="360000"`), strings.Index(s, `cx="720000"`)
	if behind < 0 || front < 0 || behind > front {
		t.Fatalf("the master object is not under the page:\n%s", s)
	}
}

func TestMasterObjectsHidden(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.autoS = layout("PM", "10in", "7.5in") + `<style:style style:name="DP"` +
		` style:family="drawing-page"><style:drawing-page-properties` +
		` presentation:background-objects-visible="false"/></style:style>`
	f.masters = `<style:master-page style:name="Master" style:page-layout-name="PM">` +
		`<draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"/>` +
		`</style:master-page>`
	f.page(` draw:style-name="DP"`, "")
	not(t, convert(t, f.zip(t)).slide(1), `cx="360000"`)
}

func TestHeaderOnlyWhereShown(t *testing.T) {
	head := `<draw:frame presentation:class="header" svg:width="8cm" svg:height="1cm">` +
		`<draw:text-box><text:p>Head</text:p></draw:text-box></draw:frame>`
	f := newFile()
	f.masters = `<style:master-page style:name="Master" style:page-layout-name="PM">` +
		head + `</style:master-page>`
	f.page("", "")
	not(t, convert(t, f.zip(t)).slide(1), `<a:t>Head</a:t>`)

	f = newFile()
	f.autoS = layout("PM", "10in", "7.5in") + `<style:style style:name="DP"` +
		` style:family="drawing-page"><style:drawing-page-properties` +
		` presentation:display-header="true"/></style:style>`
	f.masters = `<style:master-page style:name="Master" style:page-layout-name="PM">` +
		head + `</style:master-page>`
	f.page(` draw:style-name="DP"`, "")
	want(t, convert(t, f.zip(t)).slide(1), `<a:t>Head</a:t>`)
}

func TestEmptyPlaceholderIsNotDrawn(t *testing.T) {
	f := newFile().page("", `<draw:frame presentation:class="title"`+
		` presentation:placeholder="true" svg:width="10cm" svg:height="2cm">`+
		`<draw:text-box/></draw:frame>`)
	not(t, convert(t, f.zip(t)).slide(1), `<p:sp>`)
}

func TestGroupsAreFlattened(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:g><draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"/>`+
		`<draw:g><draw:ellipse draw:style-name="G" svg:width="1cm" svg:height="1cm"/></draw:g>`+
		`</draw:g>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `name="Shape 1"`)
	want(t, s, `name="Shape 2"`)
	not(t, s, `<p:grpSp>`)
}
