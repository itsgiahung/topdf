package odppptx

import (
	"errors"
	"strings"
	"testing"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// A file with no master page at all is still a presentation: its pages must
// render their own shapes instead of the whole file being refused.
func TestNoMasterPage(t *testing.T) {
	f := newFile()
	f.masters = ""
	f.page("", frame("", `<text:p>Hello</text:p>`))
	r := convert(t, f.zip(t))
	want(t, r.slide(1), `<a:t>Hello</a:t>`)
}

// skewX leans against its angle, the way LibreOffice draws it: a box of one
// inch skewed by 45 degrees has its bottom edge moved to the left, so the
// outline grows to the left of the place the file gives.
func TestSkewXLeansAgainstItsAngle(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"`+
		` draw:transform="skewX (45deg)"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:off x="-914400" y="0"/><a:ext cx="1828800" cy="914400"/>`)
	want(t, s, `<a:custGeom>`)
	want(t, s, `<a:moveTo><a:pt x="914400" y="0"/></a:moveTo>`)
	want(t, s, `<a:lnTo><a:pt x="1828800" y="0"/></a:lnTo>`)
	want(t, s, `<a:lnTo><a:pt x="914400" y="914400"/></a:lnTo>`)
	want(t, s, `<a:lnTo><a:pt x="0" y="914400"/></a:lnTo>`)
}

// An ellipsoid gradient of the file is a radial one, not a straight line.
func TestEllipsoidGradientIsRadial(t *testing.T) {
	f := newFile()
	f.common = `<draw:gradient draw:name="G1" draw:style="ellipsoid" draw:cx="50%"` +
		` draw:cy="50%" draw:start-color="#ff0000" draw:end-color="#0000ff"/>`
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="gradient" draw:fill-gradient-name="G1"/>` +
		`</style:style>`
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"/>`)
	want(t, convert(t, f.zip(t)).slide(1), `<a:path path="circle">`)
}

// A transparency gradient over a solid fill is drawn as the same colour at two
// opacities, not as an opaque cover that hides everything under it.
func TestTransparencyGradientOverSolid(t *testing.T) {
	f := newFile()
	f.common = `<draw:opacity draw:name="T1" draw:style="ellipsoid" draw:cx="50%"` +
		` draw:cy="85%" draw:start="20%" draw:end="90%" draw:angle="0" draw:border="25%"/>`
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="solid" draw:fill-color="#ffffff"` +
		` draw:opacity-name="T1"/></style:style>`
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:gradFill rotWithShape="0"><a:gsLst>`)
	// the centre of the gradient takes draw:end, its border takes draw:start
	want(t, s, `<a:gs pos="0"><a:srgbClr val="FFFFFF"><a:alpha val="90000"/></a:srgbClr></a:gs>`)
	want(t, s, `<a:gs pos="100000"><a:srgbClr val="FFFFFF"><a:alpha val="20000"/></a:srgbClr></a:gs>`)
	want(t, s, `<a:path path="circle"><a:fillToRect l="50000" t="85000" r="50000" b="15000"/>`)
}

// A fill of zero opacity is fully transparent, not fully opaque.
func TestZeroOpacityIsTransparent(t *testing.T) {
	f := newFile()
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="solid" draw:fill-color="#000000"` +
		` draw:opacity="0%"/></style:style>`
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:solidFill><a:srgbClr val="000000"><a:alpha val="0"/></a:srgbClr></a:solidFill>`)
}

// A linear gradient of 20 degrees runs down the paper and to the right, the
// way LibreOffice draws it: its axis is a quarter turn minus the angle.
func TestGradientAngle(t *testing.T) {
	f := newFile()
	f.common = `<draw:gradient draw:name="G1" draw:style="linear" draw:start-color="#ff0000"` +
		` draw:end-color="#0000ff" draw:angle="200"/>`
	f.autoC = `<style:style style:name="G" style:family="graphic">` +
		`<style:graphic-properties draw:fill="gradient" draw:fill-gradient-name="G1"/>` +
		`</style:style>`
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"/>`)
	want(t, convert(t, f.zip(t)).slide(1), `<a:lin ang="4200000" scaled="1"/>`)
}

// One picture that a thousand shapes show is unpacked once, not a thousand
// times: the room a reader gives the parts of the file is not spent on the
// same picture again and again, which would drop the ones that come last.
func TestPictureIsUnpackedOnce(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n0123456789"), make([]byte, 300000)...)
	f := newFile()
	f.more = parts{"Pictures/p.png": string(png)}
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		b.WriteString(`<draw:frame svg:width="1in" svg:height="1in">` +
			`<draw:image xlink:href="Pictures/p.png"/></draw:frame>`)
	}
	f.page("", b.String())
	s := convert(t, f.zip(t)).slide(1)
	if got := strings.Count(s, "<p:pic>"); got != 1000 {
		t.Fatalf("got %d pictures, want 1000", got)
	}
}

// The words of one paragraph cannot grow the deck without bound: every run
// that is written is counted as work.
func TestRunsAreBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<draw:frame svg:width="4in" svg:height="1in"><draw:text-box><text:p>`)
	for i := 0; i <= maxWork; i++ {
		b.WriteString(`<text:s text:c="200"/>`)
	}
	b.WriteString(`</text:p></draw:text-box></draw:frame>`)
	f := newFile().page("", b.String())
	if err := broken(t, f.zip(t)); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("got %v, want ErrTooBig", err)
	}
}

// A page that names a master page that the file does not have takes the first
// master page of the file, which is the same from one run to the next.
func TestFirstMasterIsTheFallback(t *testing.T) {
	f := newFile()
	f.autoS = layout("PM", "10in", "7.5in") + layout("PM2", "10in", "7.5in")
	f.masters = `<style:master-page style:name="Master1" style:page-layout-name="PM">` +
		`<draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"/>` +
		`</style:master-page><style:master-page style:name="Master2" style:page-layout-name="PM2">` +
		`<draw:rect draw:style-name="G" svg:width="2cm" svg:height="2cm"/>` +
		`</style:master-page>`
	f.autoC = solid("G", "#000000")
	f.pages = append(f.pages, `<draw:page draw:name="p" draw:master-page-name="Missing"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `cx="360000"`)
	not(t, s, `cx="720000"`)
}

// The notes of a page put no words on the paper.
func TestNotesPutNoWordsOnThePage(t *testing.T) {
	f := newFile().page("", `<presentation:notes><draw:frame svg:width="4in"`+
		` svg:height="1in"><draw:text-box><text:p>Notes</text:p></draw:text-box>`+
		`</draw:frame></presentation:notes>`)
	not(t, convert(t, f.zip(t)).slide(1), `<a:t>Notes</a:t>`)
}
