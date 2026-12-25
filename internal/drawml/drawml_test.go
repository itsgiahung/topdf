package drawml

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// The theme of Office, cut down to what the tests read.
const themeXML = `<?xml version="1.0"?><a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Office"><a:themeElements>` +
	`<a:clrScheme name="Office"><a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1><a:lt1><a:sysClr val="window" lastClr="FFFFFF"/></a:lt1>` +
	`<a:dk2><a:srgbClr val="44546A"/></a:dk2><a:lt2><a:srgbClr val="E7E6E6"/></a:lt2>` +
	`<a:accent1><a:srgbClr val="4472C4"/></a:accent1><a:accent2><a:srgbClr val="ED7D31"/></a:accent2>` +
	`<a:accent3><a:srgbClr val="A5A5A5"/></a:accent3><a:accent4><a:srgbClr val="FFC000"/></a:accent4>` +
	`<a:accent5><a:srgbClr val="5B9BD5"/></a:accent5><a:accent6><a:srgbClr val="70AD47"/></a:accent6>` +
	`<a:hlink><a:srgbClr val="0563C1"/></a:hlink><a:folHlink><a:srgbClr val="954F72"/></a:folHlink></a:clrScheme>` +
	`<a:fontScheme name="Office"><a:majorFont><a:latin typeface="Calibri Light"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont>` +
	`<a:minorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme>` +
	`<a:fmtScheme name="Office"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill>` +
	`<a:gradFill><a:gsLst><a:gs pos="0"><a:schemeClr val="phClr"><a:tint val="50000"/></a:schemeClr></a:gs>` +
	`<a:gs pos="100000"><a:schemeClr val="phClr"><a:shade val="80000"/></a:schemeClr></a:gs></a:gsLst><a:lin ang="5400000"/></a:gradFill>` +
	`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst>` +
	`<a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>` +
	`<a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>` +
	`<a:ln w="25400"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst>` +
	`<a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>` +
	`<a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill>` +
	`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst>` +
	`</a:fmtScheme></a:themeElements></a:theme>`

// pack zips the parts of a test file.
func pack(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(text))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// newContext gives a context on a small package with a theme and one picture.
func newContext(t *testing.T, extra map[string]string) *Context {
	t.Helper()
	parts := map[string]string{
		"ppt/theme/theme1.xml":             themeXML,
		"ppt/slides/slide1.xml":            `<p:sld/>`,
		"ppt/slides/_rels/slide1.xml.rels": `<Relationships><Relationship Id="rId9" Type="http://x/image" Target="../media/a.png"/></Relationships>`,
		"ppt/media/a.png":                  "\x89PNG\r\n\x1a\nxxxx",
	}
	for name, text := range extra {
		parts[name] = text
	}
	f, err := ooxml.Open(pack(t, parts))
	if err != nil {
		t.Fatal(err)
	}
	theme, err := ooxml.ReadTheme(f, "ppt/theme/theme1.xml")
	if err != nil {
		t.Fatal(err)
	}
	rels, err := f.Rels("ppt/slides/slide1.xml")
	if err != nil {
		t.Fatal(err)
	}
	return &Context{File: f, Rels: rels, Theme: theme, Doc: &ooxml.Docx{}}
}

// node reads one literal element, as the files write them.
func node(t *testing.T, text string) *ooxml.Node {
	t.Helper()
	f, err := ooxml.Open(pack(t, map[string]string{"a.xml": text}))
	if err != nil {
		t.Fatal(err)
	}
	n, err := f.XML("a.xml")
	if err != nil || n == nil {
		t.Fatalf("%v %v", err, err)
	}
	return n
}

// draw draws one element and gives the runs it makes.
func drawXML(t *testing.T, c *Context, text string, box Box) string {
	t.Helper()
	runs, _, err := c.Draw(node(t, text), box)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func want(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			at := strings.Index(got, p[:min(len(p), 12)])
			t.Errorf("%s missing in %s", p, window(got, at))
		}
	}
}

// window shows a little of a long string around a place, for a failure note.
func window(s string, at int) string {
	if at < 0 {
		at = 0
	}
	return s[max(0, at-80):min(len(s), at+120)]
}

func TestTextLook(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:sp xmlns:p="p" xmlns:a="a"><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="1828800" cy="914400"/></a:xfrm>`+
		`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="EEEEEE"/></a:solidFill><a:ln><a:noFill/></a:ln></p:spPr>`+
		`<p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:spcBef><a:spcPts val="700"/></a:spcBef></a:pPr></a:p><a:p><a:pPr algn="ctr" marL="342900" indent="-342900"><a:spcBef><a:spcPct val="50000"/></a:spcBef>`+
		`<a:buChar char="&#8226;"/></a:pPr>`+
		`<a:r><a:rPr sz="2000" b="1" i="0" u="sng" baseline="30000"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill><a:latin typeface="Arial"/></a:rPr><a:t>Hi there</a:t></a:r></a:p></p:txBody></p:sp>`, Box{})
	want(t, got,
		`<w:jc w:val="center"/>`,
		`<w:ind w:left="540" w:hanging="540"/>`,
		`<w:spacing w:beforeLines="50"/>`,
		`<w:rFonts w:ascii="Arial" w:hAnsi="Arial"/>`,
		`<w:b/>`,
		`<w:i w:val="0"/>`,
		`<w:u w:val="single"/>`,
		`<w:vertAlign w:val="superscript"/>`,
		`<w:color w:val="FF0000"/>`,
		`<w:sz w:val="40"/>`,
		`<w:t xml:space="preserve">•</w:t><w:tab/>`,
		`<w:t xml:space="preserve">Hi there</w:t>`,
		`<wp:extent cx="1828800" cy="914400"/>`,
	)
	if strings.Contains(got, `w:before="140"`) {
		t.Error("space before the first paragraph")
	}
}

func TestTextInheritance(t *testing.T) {
	c := newContext(t, nil)
	// The shape says nothing; the layout's placeholder says bold, the master's
	// text styles say italic and 12 points.
	c.Styles = []*ooxml.Node{
		node(t, `<x><a:lvl1pPr><a:defRPr b="1"/></a:lvl1pPr></x>`),
		node(t, `<x><a:lvl1pPr><a:defRPr i="1" sz="1200"/></a:lvl1pPr></x>`),
	}
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr>`+
		`<p:txBody><a:p><a:pPr lvl="0"/><a:r><a:t>words</a:t></a:r></a:p></p:txBody></p:sp>`, Box{})
	want(t, got, `<w:b/>`, `<w:i/>`, `<w:sz w:val="24"/>`)
	if strings.Contains(got, `<w:color`) {
		t.Errorf("a colour that nothing gives: %s", got)
	}
}

func TestAutoNum(t *testing.T) {
	c := newContext(t, nil)
	para := `<a:p><a:pPr><a:buAutoNum type="arabicPeriod" startAt="3"/></a:pPr><a:r><a:t>one</a:t></a:r></a:p>`
	sub := `<a:p><a:pPr lvl="1"><a:buAutoNum type="romanLcPeriod"/></a:pPr><a:r><a:t>deep</a:t></a:r></a:p>`
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr>`+
		`<p:txBody>`+para+para+sub+para+`</p:txBody></p:sp>`, Box{})
	for _, s := range []string{">3.<", ">4.<", ">i.<", ">5.<"} {
		if !strings.Contains(got, s) {
			t.Errorf("%s missing in %s", s, got)
		}
	}
}

// A bullet takes its glyph, its colour and its share of the size of the text.
func TestBulletLook(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm>`+
		`<a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr><p:txBody><a:p>`+
		`<a:pPr><a:buClr><a:srgbClr val="6F89F7"/></a:buClr><a:buSzPct val="60000"/>`+
		`<a:buFont typeface="Wingdings"/><a:buChar char="w"/></a:pPr>`+
		`<a:r><a:rPr lang="en-US" sz="3000"/><a:t>Major</a:t></a:r></a:p></p:txBody></p:sp>`, Box{})
	// 30 points at 60 percent is 18 points; a mark of a font of pictures shows at
	// 55 percent of that, 9.9 points, that is 19 half-points.
	want(t, got, `<w:t xml:space="preserve">◆</w:t>`, `<w:color w:val="6F89F7"/>`,
		`<w:sz w:val="19"/><w:szCs w:val="19"/>`, `<w:sz w:val="60"/>`) // the text keeps its 30 points
}

func TestFillAndLine(t *testing.T) {
	c := newContext(t, nil)
	for text, wants := range map[string][]string{
		`<a:solidFill><a:srgbClr val="FF0000"><a:alpha val="50000"/></a:srgbClr></a:solidFill>`: {
			`<a:solidFill><a:srgbClr val="FF0000"><a:alpha val="50000"/></a:srgbClr></a:solidFill>`},
		`<a:pattFill prst="pct20"><a:fgClr><a:srgbClr val="FFFFFF"/></a:fgClr><a:bgClr><a:srgbClr val="000000"/></a:bgClr></a:pattFill>`: {
			`<a:srgbClr val="7F7F7F"/>`},
		`<a:gradFill><a:gsLst><a:gs pos="0"><a:srgbClr val="FF0000"/></a:gs><a:gs pos="100000"><a:srgbClr val="0000FF"/></a:gs></a:gsLst><a:lin ang="5400000"/></a:gradFill>`: {
			`<a:gradFill`, `<a:gs pos="0"><a:srgbClr val="FF0000"/></a:gs>`, `<a:lin ang="5400000" scaled="0"/>`},
		`<a:noFill/>`: {`<a:noFill/>`},
		`<a:solidFill><a:schemeClr val="accent1"><a:lumMod val="50000"/></a:schemeClr></a:solidFill>`: {
			`<a:srgbClr val="203864"/>`}, // 4472C4 at half light
	} {
		got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm>`+text+
			`<a:ln w="25400"><a:solidFill><a:srgbClr val="00FF00"/></a:solidFill><a:prstDash val="dash"/>`+
			`<a:tailEnd type="triangle"/></a:ln></p:spPr></p:sp>`, Box{})
		want(t, got, `<a:ln w="25400"><a:solidFill><a:srgbClr val="00FF00"/></a:solidFill><a:prstDash val="dash"/><a:tailEnd type="triangle"/>`)
		want(t, got, wants...)
	}
}

func TestThemeStyle(t *testing.T) {
	c := newContext(t, nil)
	// fillRef 2 is the gradient of the theme, drawn with the colour of the reference.
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>`+
		`<p:style><a:lnRef idx="2"><a:schemeClr val="accent2"/></a:lnRef><a:fillRef idx="2"><a:schemeClr val="accent1"/></a:fillRef>`+
		`<a:effectRef idx="0"><a:schemeClr val="accent1"/></a:effectRef><a:fontRef idx="minor"><a:schemeClr val="lt1"/></a:fontRef></p:style></p:sp>`, Box{})
	want(t, got,
		`<a:gradFill`,               // the second entry of fillStyleLst
		`<a:ln w="12700">`,          // the second entry of lnStyleLst
		`<a:srgbClr val="ED7D31"/>`, // the colour of lnRef
	)
}

func TestGeometry(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm>`+
		`<a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val 20000"/><a:gd name="bad" fmla="val &lt;"/></a:avLst></a:prstGeom>`+
		`<a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr></p:sp>`, Box{})
	want(t, got, `<a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val 20000"/></a:avLst></a:prstGeom>`)
	if strings.Contains(got, `name="bad"`) {
		t.Errorf("a formula that is not arithmetic was kept: %s", got)
	}

	got = drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm><a:custGeom>`+
		`<a:avLst/><a:gdLst><a:gd name="gd1" fmla="*/ 1 w 2"/></a:gdLst><a:ahLst/><a:cxnLst/><a:rect l="0" t="0" r="r" b="b"/>`+
		`<a:pathLst><a:path w="10" h="10"><a:moveTo><a:pt x="0" y="0"/></a:moveTo><a:lnTo><a:pt x="10" y="10"/></a:lnTo><a:close/></a:path></a:pathLst>`+
		`</a:custGeom><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr></p:sp>`, Box{})
	want(t, got, `<a:custGeom><a:avLst/><a:gdLst><a:gd name="gd1" fmla="*/ 1 w 2"/></a:gdLst>`,
		`<a:path w="10" h="10"><a:moveTo><a:pt x="0" y="0"/></a:moveTo><a:lnTo><a:pt x="10" y="10"/></a:lnTo><a:close/></a:path>`)
}

func TestGroupPlace(t *testing.T) {
	c := newContext(t, nil)
	child := `<p:sp><p:spPr><a:xfrm><a:off x="10" y="10"/><a:ext cx="20" cy="10"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom>` +
		`<a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr></p:sp>`
	got := drawXML(t, c, `<p:grpSp><p:grpSpPr><a:xfrm><a:off x="1000" y="2000"/><a:ext cx="200" cy="100"/>`+
		`<a:chOff x="0" y="0"/><a:chExt cx="100" cy="50"/></a:xfrm></p:grpSpPr>`+child+`</p:grpSp>`, Box{})
	want(t, got, `<wp:posOffset>1020</wp:posOffset>`, `<wp:posOffset>2020</wp:posOffset>`, `<wp:extent cx="40" cy="20"/>`)

	// The same group, mirrored: the child is put on the other side.
	got = drawXML(t, c, `<p:grpSp><p:grpSpPr><a:xfrm flipH="1"><a:off x="1000" y="2000"/><a:ext cx="200" cy="100"/>`+
		`<a:chOff x="0" y="0"/><a:chExt cx="100" cy="50"/></a:xfrm></p:grpSpPr>`+child+`</p:grpSp>`, Box{})
	want(t, got, `<wp:posOffset>1140</wp:posOffset>`)
}

// A placeholder without a place of its own takes the one of the shape it
// stands for, and the caller's place still wins when there is one.
func TestHeirPlace(t *testing.T) {
	c := newContext(t, nil)
	c.Heirs = []*ooxml.Node{node(t, `<p:sp><p:spPr><a:xfrm><a:off x="700" y="900"/><a:ext cx="500" cy="300"/></a:xfrm>`+
		`<a:prstGeom prst="roundRect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:spPr></p:sp>`)}
	got := drawXML(t, c, `<p:sp><p:spPr/><p:txBody><a:p><a:r><a:t>Heir</a:t></a:r></a:p></p:txBody></p:sp>`, Box{})
	want(t, got, `<wp:posOffset>700</wp:posOffset>`, `<wp:posOffset>900</wp:posOffset>`,
		`<wp:extent cx="500" cy="300"/>`, `<a:prstGeom prst="roundRect">`)

	got = drawXML(t, c, `<p:sp><p:spPr/><p:txBody><a:p><a:r><a:t>Heir</a:t></a:r></a:p></p:txBody></p:sp>`, Box{X: 1, Y: 2, W: 30, H: 40})
	want(t, got, `<wp:posOffset>1</wp:posOffset>`, `<wp:extent cx="30" cy="40"/>`)
}

func TestPicture(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:pic><p:blipFill><a:blip r:embed="rId9"/><a:srcRect l="10000" t="0" r="0" b="20000"/></p:blipFill>`+
		`<p:spPr><a:xfrm><a:off x="5" y="6"/><a:ext cx="700" cy="800"/></a:xfrm></p:spPr></p:pic>`, Box{})
	want(t, got, `<pic:blipFill><a:blip r:embed="rId1"/><a:srcRect l="10000" t="0" r="0" b="20000"/>`,
		`<wp:posOffset>5</wp:posOffset>`, `<wp:extent cx="700" cy="800"/>`)
}

func TestBackdrop(t *testing.T) {
	c := newContext(t, nil)
	got, err := c.Backdrop(node(t, `<p:bg><p:bgRef idx="1001"><a:schemeClr val="accent1"/></p:bgRef></p:bg>`), Box{W: 100, H: 50})
	if err != nil {
		t.Fatal(err)
	}
	want(t, got, `<a:srgbClr val="4472C4"/>`, `<wp:extent cx="100" cy="50"/>`)

	got, err = c.Backdrop(node(t, `<p:bg><p:bgPr><a:blipFill><a:blip r:embed="rId9"/></a:blipFill></p:bgPr></p:bg>`), Box{W: 100, H: 50})
	if err != nil {
		t.Fatal(err)
	}
	want(t, got, `<pic:pic>`, `<wp:extent cx="100" cy="50"/>`)
}

func TestChart(t *testing.T) {
	c := newContext(t, map[string]string{
		"ppt/charts/chart1.xml": `<?xml version="1.0"?><c:chartSpace xmlns:c="c" xmlns:a="a" xmlns:r="r"><c:chart><c:plotArea><c:barChart>` +
			`<c:barDir val="col"/><c:ser><c:idx val="0"/><c:order val="0"/>` +
			`<c:spPr><a:solidFill><a:schemeClr val="accent2"/></a:solidFill></c:spPr>` +
			`<c:cat><c:numRef><c:numCache><c:formatCode>"0.0"</c:formatCode><c:ptCount val="2"/>` +
			`<c:pt idx="0"><c:v>1</c:v></c:pt><c:pt idx="1"><c:v>2.5</c:v></c:pt></c:numCache></c:numRef></c:cat>` +
			`<c:val><c:numRef><c:numCache><c:ptCount val="2"/><c:pt idx="0"><c:v>4</c:v></c:pt><c:pt idx="1"><c:v>5</c:v></c:pt></c:numCache></c:numRef></c:val>` +
			`</c:ser><c:axId val="1"/><c:axId val="2"/></c:barChart><c:lineChart><c:ser><c:idx val="0"/></c:ser></c:lineChart>` +
			`<c:catAx><c:axId val="1"/></c:catAx><c:valAx><c:axId val="2"/></c:valAx></c:plotArea>` +
			`<c:externalData r:id="rId1"/></c:chart><c:extLst><c:ext uri="{x}"/></c:extLst></c:chartSpace>`,
	})
	root, err := c.File.XML("ppt/charts/chart1.xml")
	if err != nil {
		t.Fatal(err)
	}
	chart := c.chartCopy(root)
	if chart == nil || !c.chartPlot(chart) {
		t.Fatal("the chart was dropped")
	}
	out := chartXML(chart)
	want(t, out,
		`<a:srgbClr val="ED7D31"/>`,           // the colour of the one series
		`<c:pt idx="0"><c:v>1.0</c:v></c:pt>`, // numbers as text, as formatted
		`<c:pt idx="1"><c:v>2.5</c:v></c:pt>`,
		`<c:pt idx="0"><c:v>Series1</c:v></c:pt>`, // a name that the file does not give
	)
	for _, bad := range []string{"lineChart", "externalData", "extLst", ` r:id=`, "schemeClr"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q is still there: %s", bad, out)
		}
	}
	if strings.Count(out, "<c:barChart>") != 1 || strings.Count(out, "<c:ser>") != 1 {
		t.Errorf("not one type and one series: %s", out)
	}
}

// Designs of PowerPoint lay a shape in the colour of the page over the slide.
func TestShapeOfThePage(t *testing.T) {
	sp := `<p:sp useBgFill="1"><p:spPr><a:prstGeom prst="rect"/></p:spPr><p:style><a:fillRef idx="1"><a:schemeClr val="accent1"/></a:fillRef></p:style></p:sp>`
	c := newContext(t, nil)
	if _, err := c.Backdrop(node(t, `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="123456"/></a:solidFill></p:bgPr></p:bg>`), Box{W: 9, H: 9}); err != nil {
		t.Fatal(err)
	}
	if got := drawXML(t, c, sp, Box{W: 100, H: 50}); !strings.Contains(got, "123456") || strings.Contains(got, "4472C4") {
		t.Errorf("not in the colour of the page: %s", got)
	}
}

// The heading of a table is white although a:fontRef, beside it, says black.
func TestHeadingColour(t *testing.T) {
	c := newContext(t, nil)
	tc := node(t, `<a:tc><a:txBody><a:p><a:r><a:t>head</a:t></a:r></a:p></a:txBody></a:tc>`)
	style := node(t, `<a:firstRow><a:tcTxStyle b="on"><a:fontRef idx="minor"><a:prstClr val="black"/></a:fontRef><a:srgbClr val="FEFEFE"/></a:tcTxStyle></a:firstRow>`)
	got, _ := c.cellText(tc, []*ooxml.Node{style})
	want(t, got, "FEFEFE")
}

func TestTableCells(t *testing.T) {
	c := newContext(t, nil)
	tbl := `<p:graphicFrame><p:xfrm><a:off x="0" y="0"/><a:ext cx="2000" cy="1000"/></p:xfrm>` +
		`<a:graphic><a:graphicData uri="http://x/table"><a:tbl>` +
		`<a:tblPr firstRow="1" bandRow="1"><a:tableStyleId>{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}</a:tableStyleId></a:tblPr><a:tblGrid><a:gridCol w="1000"/><a:gridCol w="1000"/></a:tblGrid>` +
		`<a:tr h="500"><a:tc gridSpan="2"><a:txBody><a:p><a:r><a:t>wide</a:t></a:r></a:p></a:txBody>` +
		`<a:tcPr marL="91440"/></a:tc></a:tr>` +
		`<a:tr h="500"><a:tc><a:txBody><a:p><a:r><a:t>left</a:t></a:r></a:p></a:txBody></a:tc>` +
		`<a:tc><a:txBody><a:p><a:r><a:t>right</a:t></a:r></a:p></a:txBody></a:tc></a:tr>` +
		`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`
	got := drawXML(t, c, tbl, Box{})
	// The header row with a merged cell: one box 2000 wide, then two of 1000.
	want(t, got, `<wp:extent cx="2000" cy="500"/>`, `<wp:extent cx="1000" cy="500"/>`,
		`<a:srgbClr val="4472C4"/>`, // the header of Medium Style 2, accent 1
		`<w:t xml:space="preserve">wide</w:t>`, `<w:t xml:space="preserve">left</w:t>`)
	if n := strings.Count(got, "<wps:wsp>"); n < 3 || n > 8 {
		t.Errorf("%d shapes for three cells: %s", n, got)
	}
}

// A shape keeps its own line even when its placeholder has another one.
func TestOwnLineBeatsPlaceholder(t *testing.T) {
	c := newContext(t, nil)
	heir := readTree(`<sp><spPr><ln w="9"><solidFill><srgbClr val="00FF00"/></solidFill></ln></spPr></sp>`)
	c.Heirs = []*ooxml.Node{heir}
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="100" cy="100"/></a:xfrm><a:prstGeom prst="rect"/>`+
		`<a:ln w="12700"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:ln></p:spPr></p:sp>`, Box{})
	want(t, got, `FF0000`)
	if strings.Contains(got, "00FF00") {
		t.Error("the line of the placeholder won")
	}
}

// A group turned by a quarter moves its shapes around its middle and turns them.
func TestTurnedGroup(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:grpSp><p:grpSpPr><a:xfrm rot="5400000"><a:off x="0" y="0"/><a:ext cx="1270000" cy="1270000"/>`+
		`<a:chOff x="0" y="0"/><a:chExt cx="1270000" cy="1270000"/></a:xfrm></p:grpSpPr>`+
		`<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="127000" cy="127000"/></a:xfrm><a:prstGeom prst="rect"/>`+
		`<a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></p:spPr></p:sp></p:grpSp>`, Box{})
	want(t, got, ` rot="5400000"`, `<wp:posOffset>1143000</wp:posOffset>`) // from the left to the right corner
}

// Cells without properties, in a style that the file does not define, are drawn.
func TestBareTable(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:graphicFrame><p:xfrm><a:off x="0" y="0"/><a:ext cx="1000" cy="500"/></p:xfrm><a:graphic><a:graphicData uri="http://x/table"><a:tbl>`+
		`<a:tblGrid><a:gridCol w="1000"/></a:tblGrid><a:tr h="500"><a:tc><a:txBody><a:p><a:r><a:t>bare</a:t></a:r></a:p></a:txBody></a:tc></a:tr>`+
		`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`, Box{})
	want(t, got, `>bare</w:t>`)
}

// Text runs over its box, and turned text stays where it is: the box around it
// has the same middle.
func TestTextRunsOver(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="1000" y="1000"/><a:ext cx="100" cy="100"/></a:xfrm><a:prstGeom prst="rect"/></p:spPr>`+
		`<p:txBody><a:bodyPr lIns="7" tIns="8" rIns="9" bIns="10"/><a:p><a:r><a:t>long</a:t></a:r></a:p></p:txBody></p:sp>`, Box{})
	want(t, got, `<wp:extent cx="`+num(100+2*spill)+`" cy="`+num(100+2*spill)+`"/>`, `lIns="`+num(7+spill)+`" tIns="`+num(8+spill)+`"`, `bIns="0"`)
}

// Stops are put in order, and glass in a gradient does not hide what is below.
func TestGradientStops(t *testing.T) {
	c := newContext(t, nil)
	got, _ := c.gradient(readTree(`<gradFill><gsLst><gs pos="100000"><srgbClr val="000000"/></gs><gs pos="0"><srgbClr val="FFFFFF"/></gs></gsLst></gradFill>`), "")
	if strings.Index(got, "FFFFFF") > strings.Index(got, "000000") {
		t.Error("the stops are out of order: ", got)
	}
	if got, _ = c.gradient(readTree(`<gradFill><gsLst><gs pos="0"><srgbClr val="FF0000"><alpha val="0"/></srgbClr></gs><gs pos="100000"><srgbClr val="FF0000"/></gs></gsLst><lin ang="0"/></gradFill>`), ""); !strings.Contains(got, "<a:blipFill>") {
		t.Error("glass was lost: ", got)
	}
}

// A gradient whose stops cannot be drawn is no fill, not a stack overflow.
func TestEmptyGradient(t *testing.T) {
	c := newContext(t, nil)
	got := drawXML(t, c, `<p:sp><p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="914400" cy="914400"/></a:xfrm>`+
		`<a:gradFill><a:gsLst><a:gs pos="0"><a:schemeClr val="nope"/></a:gs></a:gsLst></a:gradFill>`+
		`<a:ln><a:solidFill><a:srgbClr val="000000"/></a:solidFill></a:ln></p:spPr></p:sp>`, Box{})
	want(t, got, `<a:noFill/>`, `<a:srgbClr val="000000"/>`)
}

// A series of a line chart says only what its line looks like; the fill that
// is added for its colour does not take the line away.
func TestSeriesLineKept(t *testing.T) {
	c := newContext(t, map[string]string{
		"ppt/charts/chart1.xml": `<?xml version="1.0"?><c:chartSpace xmlns:c="c" xmlns:a="a"><c:chart><c:plotArea><c:lineChart>` +
			`<c:ser><c:idx val="0"/><c:order val="0"/>` +
			`<c:spPr><a:ln w="28800"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill><a:round/></a:ln></c:spPr>` +
			`<c:cat><c:strRef><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>a</c:v></c:pt></c:strCache></c:strRef></c:cat>` +
			`<c:val><c:numRef><c:numCache><c:ptCount val="1"/><c:pt idx="0"><c:v>4</c:v></c:pt></c:numCache></c:numRef></c:val>` +
			`</c:ser></c:lineChart></c:plotArea></c:chart></c:chartSpace>`,
	})
	root, err := c.File.XML("ppt/charts/chart1.xml")
	if err != nil {
		t.Fatal(err)
	}
	chart := c.chartCopy(root)
	if chart == nil || !c.chartPlot(chart) {
		t.Fatal("the chart was dropped")
	}
	out := chartXML(chart)
	want(t, out, `<a:ln w="28800"><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill><a:round/></a:ln>`,
		`<a:solidFill><a:srgbClr val="4472C4"/></a:solidFill>`) // the colour of the theme as its fill
}

// The cells that a wide one covers stand in the file: the one after them is
// still in its own column.
func TestTableAfterWideCell(t *testing.T) {
	cell := func(attr, text string) string {
		return `<a:tc` + attr + `><a:txBody><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></a:txBody></a:tc>`
	}
	got := drawXML(t, newContext(t, nil), `<p:graphicFrame><p:xfrm><a:off x="0" y="0"/><a:ext cx="6000" cy="500"/></p:xfrm>`+
		`<a:graphic><a:graphicData uri="http://x/table"><a:tbl><a:tblGrid><a:gridCol w="1000"/><a:gridCol w="2000"/><a:gridCol w="4000"/></a:tblGrid>`+
		`<a:tr h="500">`+cell(` gridSpan="2"`, "wide")+cell(` hMerge="1"`, "")+cell("", "last")+`</a:tr></a:tbl></a:graphicData></a:graphic></p:graphicFrame>`, Box{})
	want(t, got, `>wide</w:t>`, `>last</w:t>`)
}

// The part says what PowerPoint implies: the title of one series, the size of
// text and the format of the data labels.
func TestChartSpelledOut(t *testing.T) {
	c := newContext(t, nil)
	root := readTree(`<chartSpace><chart><autoTitleDeleted val="0"/><plotArea><pieChart><ser><idx val="0"/><tx><v>Share</v></tx>` +
		`<val><numRef><numCache><formatCode>General</formatCode><pt idx="0"><v>-0.35</v></pt></numCache></numRef></val></ser>` +
		`<dLbls><numFmt formatCode="0%" sourceLinked="0"/></dLbls></pieChart></plotArea></chart></chartSpace>`)
	if !c.chartPlot(root) {
		t.Fatal("the chart was dropped")
	}
	c.spellOut(root)
	want(t, chartXML(root), `<c:v>0.35</c:v>`, `<c:formatCode>0%</c:formatCode>`, `<c:v>Share</c:v></c:pt></c:strCache></c:strRef></c:tx><c:txPr>`,
		`<a:defRPr sz="2160" b="1"><a:latin typeface="+mn-lt"/></a:defRPr>`, `<a:defRPr sz="1800"/>`)
}

func TestTintIsLight(t *testing.T) {
	theme := &ooxml.Theme{}
	if got, _, _ := theme.Color(readTree(`<srgbClr val="4F81BD"><tint val="40000"/></srgbClr>`), nil, ""); got != "D0D8E8" {
		t.Error(got)
	}
}

func TestAutoNumRestarts(t *testing.T) {
	var counter numbering
	var got []string
	for _, kind := range []string{"arabicPeriod", "arabicPeriod", "alphaLcParenR", "arabicPeriod", "circleNumDbPlain"} {
		pPr := readTree(`<pPr><buAutoNum type="` + kind + `"/></pPr>`)
		_, text, _ := bullet(chain{pPr: pPr}, &counter)
		got = append(got, text)
	}
	if s := strings.Join(got, " "); s != "1. 2. a) 1. ①" {
		t.Error(s)
	}
}

func TestDateField(t *testing.T) {
	day := time.Date(2026, 3, 5, 14, 7, 0, 0, time.UTC)
	for _, c := range [][3]string{
		{"datetime1", "", "3/5/2026"}, {"datetime1", "vi-VN", "05/03/2026"},
		{"datetime2", "en-US", "Thursday, March 5, 2026"}, {"datetime3", "vi-VN", "ngày 5 tháng 3 năm 2026"},
		{"datetime1", "en-GB", ""}, {"datetime99", "en-US", ""}, {"slidenum", "", ""},
	} {
		if got, _ := dateText(c[0], c[1], day); got != c[2] {
			t.Errorf("%v: %q", c, got)
		}
	}
}

// A mark has its own font, and the squares of Wingdings keep their size.
func TestBulletFont(t *testing.T) {
	c := newContext(t, nil)
	ch := chain{pPr: readTree(`<pPr><buFont typeface="Arial"/></pPr>`)}
	want(t, c.bulletRun(ch, 2000, "•", "", 100000, false), `w:ascii="Arial"`)
	want(t, c.bulletRun(ch, 2000, "■", "", 100000, true), `<w:sz w:val="40"/>`)
}

// Text follows the mark at once unless the paragraph has an indent for it.
func TestBulletWithoutIndent(t *testing.T) {
	c := newContext(t, nil)
	for indent, tab := range map[string]bool{"": false, "0": false, "-342900": true} {
		ch := chain{pPr: readTree(`<pPr indent="` + indent + `"/>`)}
		if got := c.bulletRun(ch, 2000, "•", "", 100000, false); strings.Contains(got, "<w:tab/>") != tab {
			t.Errorf("indent %q: %s", indent, got)
		}
	}
}
