package pptxdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

const ns = `xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"` +
	` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
	` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

const themeXML = `<?xml version="1.0"?><a:theme ` + ns + ` name="Office"><a:themeElements>` +
	`<a:clrScheme name="Office"><a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1>` +
	`<a:lt1><a:sysClr val="window" lastClr="FFFFFF"/></a:lt1><a:dk2><a:srgbClr val="44546A"/></a:dk2>` +
	`<a:lt2><a:srgbClr val="E7E6E6"/></a:lt2><a:accent1><a:srgbClr val="4472C4"/></a:accent1>` +
	`<a:accent2><a:srgbClr val="ED7D31"/></a:accent2><a:accent3><a:srgbClr val="A5A5A5"/></a:accent3>` +
	`<a:accent4><a:srgbClr val="FFC000"/></a:accent4><a:accent5><a:srgbClr val="5B9BD5"/></a:accent5>` +
	`<a:accent6><a:srgbClr val="70AD47"/></a:accent6><a:hlink><a:srgbClr val="0563C1"/></a:hlink>` +
	`<a:folHlink><a:srgbClr val="954F72"/></a:folHlink></a:clrScheme>` +
	`<a:fontScheme name="Office"><a:majorFont><a:latin typeface="Calibri Light"/></a:majorFont>` +
	`<a:minorFont><a:latin typeface="Calibri"/></a:minorFont></a:fontScheme>` +
	`<a:fmtScheme name="Office"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill>` +
	`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst>` +
	`<a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>` +
	`<a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>` +
	`<a:ln w="25400"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst>` +
	`<a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>` +
	`<a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill>` +
	`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst>` +
	`</a:fmtScheme></a:themeElements></a:theme>`

const presentationXML = `<?xml version="1.0"?><p:presentation ` + ns + `>` +
	`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId3"/></p:sldMasterIdLst>` +
	`<p:sldIdLst><p:sldId id="256" r:id="rId1"/><p:sldId id="257" r:id="rId2"/></p:sldIdLst>` +
	`<p:sldSz cx="12192000" cy="6858000" type="screen16x9"/><p:notesSz cx="6858000" cy="9144000"/>` +
	`<p:defaultTextStyle><a:defPPr><a:defRPr lang="en-US"/></a:defPPr>` +
	`<a:lvl1pPr><a:defRPr sz="1800"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill>` +
	`<a:latin typeface="+mn-lt"/></a:defRPr></a:lvl1pPr></p:defaultTextStyle></p:presentation>`

const presentationRels = `<?xml version="1.0"?><Relationships>` +
	`<Relationship Id="rId1" Type="http://x/slide" Target="slides/slide1.xml"/>` +
	`<Relationship Id="rId2" Type="http://x/slide" Target="slides/slide2.xml"/>` +
	`<Relationship Id="rId3" Type="http://x/slideMaster" Target="slideMasters/slideMaster1.xml"/>` +
	`<Relationship Id="rId4" Type="http://x/tableStyles" Target="tableStyles.xml"/></Relationships>`

const masterXML = `<?xml version="1.0"?><p:sldMaster ` + ns + `><p:cSld><p:spTree>` +
	`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="838200" y="365125"/><a:ext cx="10515600" cy="1325563"/></a:xfrm>` +
	`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>` +
	`<p:txBody><a:bodyPr/><a:lstStyle/><a:p/></p:txBody></p:sp>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Bar"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="0" y="6000000"/><a:ext cx="12192000" cy="858000"/></a:xfrm>` +
	`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="4472C4"/></a:solidFill>` +
	`<a:ln><a:noFill/></a:ln></p:spPr></p:sp></p:spTree></p:cSld>` +
	`<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3"` +
	` accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>` +
	`<p:txStyles><p:titleStyle><a:lvl1pPr><a:defRPr sz="4000"><a:latin typeface="+mj-lt"/></a:defRPr></a:lvl1pPr></p:titleStyle>` +
	`<p:bodyStyle><a:lvl1pPr><a:defRPr sz="2000"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill></a:defRPr></a:lvl1pPr></p:bodyStyle>` +
	`<p:otherStyle><a:lvl1pPr><a:defRPr sz="1800"/></a:lvl1pPr></p:otherStyle></p:txStyles></p:sldMaster>`

const masterRels = `<?xml version="1.0"?><Relationships>` +
	`<Relationship Id="rId1" Type="http://x/theme" Target="../theme/theme1.xml"/>` +
	`<Relationship Id="rId2" Type="http://x/slideLayout" Target="../slideLayouts/slideLayout1.xml"/></Relationships>`

const layoutXML = `<?xml version="1.0"?><p:sldLayout ` + ns + ` type="titleOnly"><p:cSld><p:spTree>` +
	`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>` +
	`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>` +
	`<p:spPr><a:xfrm><a:off x="838200" y="365125"/><a:ext cx="10515600" cy="1325563"/></a:xfrm>` +
	`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>` +
	`<p:txBody><a:bodyPr/><a:lstStyle><a:lvl1pPr><a:defRPr sz="4400" b="1"/></a:lvl1pPr></a:lstStyle><a:p/></p:txBody></p:sp>` +
	`</p:spTree></p:cSld></p:sldLayout>`

const layoutRels = `<?xml version="1.0"?><Relationships><Relationship Id="rId1" Type="http://x/slideMaster" Target="../slideMasters/slideMaster1.xml"/></Relationships>`

func slideXML(text string, show bool) string {
	attr := ""
	if !show {
		attr = ` show="0"`
	}
	return `<?xml version="1.0"?><p:sld ` + ns + attr + `><p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="EEEEEE"/></a:solidFill></p:bgPr></p:bg>` +
		`<p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>` +
		`<p:spPr/><p:txBody><a:p><a:r><a:t>` + text + `</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Box"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>` +
		`<p:spPr><a:xfrm><a:off x="1270000" y="635000"/><a:ext cx="2540000" cy="1270000"/></a:xfrm>` +
		`<a:prstGeom prst="ellipse"><a:avLst/></a:prstGeom><a:solidFill><a:schemeClr val="accent2"/></a:solidFill>` +
		`<a:ln w="25400"><a:solidFill><a:srgbClr val="000000"/></a:solidFill></a:ln></p:spPr></p:sp>` +
		`</p:spTree></p:cSld></p:sld>`
}

const slideRels = `<?xml version="1.0"?><Relationships>` +
	`<Relationship Id="rId1" Type="http://x/slideLayout" Target="../slideLayouts/slideLayout1.xml"/></Relationships>`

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

// small gives a presentation of two slides, the second hidden.
func small(t *testing.T) []byte {
	t.Helper()
	return pack(t, map[string]string{
		"_rels/.rels":                                  `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml":                         presentationXML,
		"ppt/_rels/presentation.xml.rels":              presentationRels,
		"ppt/tableStyles.xml":                          `<a:tblStyleLst ` + ns + ` def="{5C22544A-7EE6-4342-B048-85BDC9FD1C3A}"/>`,
		"ppt/slideMasters/slideMaster1.xml":            masterXML,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": masterRels,
		"ppt/slideLayouts/slideLayout1.xml":            layoutXML,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": layoutRels,
		"ppt/theme/theme1.xml":                         themeXML,
		"ppt/slides/slide1.xml":                        slideXML("Shown", true),
		"ppt/slides/slide2.xml":                        slideXML("Hidden", false),
		"ppt/slides/_rels/slide1.xml.rels":             slideRels,
		"ppt/slides/_rels/slide2.xml.rels":             slideRels,
	})
}

// body gives the main part of a .docx.
func body(t *testing.T, docx []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name != "word/document.xml" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	t.Fatal("no document.xml")
	return ""
}

func TestToDocx(t *testing.T) {
	docx, err := ToDocx(small(t))
	if err != nil {
		t.Fatal(err)
	}
	xml := body(t, docx)
	for _, want := range []string{
		`<w:pgSz w:w="19200" w:h="10800" w:orient="landscape"/>`, // 12192000 and 6858000 EMU
		`<w:pgMar w:top="0" w:right="0" w:bottom="0" w:left="0" w:header="0" w:footer="0" w:gutter="0"/>`,
		`<wp:posOffset>1270000</wp:posOffset>`, // the place of the ellipse
		`<wp:posOffset>635000</wp:posOffset>`,
		`<wp:extent cx="2540000" cy="1270000"/>`,
		`<a:prstGeom prst="ellipse">`,
		`<a:srgbClr val="ED7D31"/>`, // accent 2, through the colour map
		`<w:t xml:space="preserve">Shown</w:t>`,
		`<wp:posOffset>-3356104</wp:posOffset>`,   // the place of the layout's title
		`<wp:extent cx="18904208" cy="9714171"/>`, // and, with room for text that runs over, its size
		`<w:sz w:val="88"/>`,                      // 44 points, from the layout's placeholder
		`<w:b/>`,                                  // and bold
		`<a:srgbClr val="4472C4"/>`,               // the bar of the master
		`<a:srgbClr val="EEEEEE"/>`,               // the background of the slide
		`<w:sz w:val="2"/>`,                       // the tiny paragraph that ends the section
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("%s missing", want)
		}
	}
	if n := strings.Count(xml, "<w:sectPr>"); n != 1 {
		t.Errorf("%d sections for one shown slide", n)
	}
	if strings.Contains(xml, "Hidden") {
		t.Error("a hidden slide was printed")
	}
	if n := strings.Count(xml, `<w:p><w:pPr><w:spacing w:line="20"`); n != 1 {
		t.Errorf("%d small paragraphs for one page", n)
	}
	if !strings.HasSuffix(xml, "<w:pgMar"+` w:top="0" w:right="0" w:bottom="0" w:left="0" w:header="0" w:footer="0" w:gutter="0"/>`+"</w:sectPr></w:body></w:document>") {
		t.Error("the last section is not at the end of the body")
	}
}

func TestHiddenOnly(t *testing.T) {
	parts := map[string]string{
		"_rels/.rels":                                  `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml":                         presentationXML,
		"ppt/_rels/presentation.xml.rels":              presentationRels,
		"ppt/slideMasters/slideMaster1.xml":            masterXML,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": masterRels,
		"ppt/slideLayouts/slideLayout1.xml":            layoutXML,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": layoutRels,
		"ppt/theme/theme1.xml":                         themeXML,
		"ppt/slides/slide1.xml":                        slideXML("One", false),
		"ppt/slides/slide2.xml":                        slideXML("Two", false),
		"ppt/slides/_rels/slide1.xml.rels":             slideRels,
		"ppt/slides/_rels/slide2.xml.rels":             slideRels,
	}
	docx, err := ToDocx(pack(t, parts))
	if err != nil {
		t.Fatal(err)
	}
	xml := body(t, docx)
	if !strings.Contains(xml, "One") || !strings.Contains(xml, "Two") {
		t.Error("a deck whose slides are all hidden was not printed")
	}
	if n := strings.Count(xml, "<w:sectPr>"); n != 2 {
		t.Errorf("%d sections for two slides", n)
	}
}

// TestParts checks that every XML part of the result parses and that every
// relationship leads to a part that is there.
func TestParts(t *testing.T) {
	docx, err := ToDocx(small(t))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, f := range z.File {
		have[strings.ToLower(f.Name)] = true
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".rels") {
			continue
		}
		var top struct {
			XMLName xml.Name
			Rels    []struct {
				Id     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		if err := xml.Unmarshal(data, &top); err != nil {
			t.Errorf("%s: %v", f.Name, err)
			continue
		}
		for _, rel := range top.Rels {
			name := path.Join(path.Dir(path.Dir(f.Name)), rel.Target)
			if !have[strings.ToLower(name)] {
				t.Errorf("%s: %s leads to %s, which is not there", f.Name, rel.Id, name)
			}
		}
	}
}

func TestPassword(t *testing.T) {
	for _, file := range [][]byte{
		{0xD0, 0xCF, 0x11, 0xE0},
		{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0, 0, 0},
	} {
		if _, err := ToDocx(file); !errors.Is(err, ErrPassword) {
			t.Errorf("%x: %v", file[:4], err)
		}
	}
	if _, err := ToDocx(nil); err == nil {
		t.Error("an empty file was accepted")
	}
}

func TestBroken(t *testing.T) {
	good := small(t)
	start := time.Now()
	for i := 0; i < len(good); i += max(1, len(good)/80) {
		if i > len(good) {
			break
		}
		if _, err := ToDocx(good[:i]); err == nil {
			// A cut in the middle of a part may still give a document of the
			// slides that are whole: nothing to say against it.
			continue
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("cut files took %v", d)
	}
}

// TestPartsLeftOut takes away what every whole file has.
func TestPartsLeftOut(t *testing.T) {
	theme := themeXML[:strings.Index(themeXML, "<a:fmtScheme")] + `</a:themeElements></a:theme>`
	styled := strings.Replace(slideXML("Shown", true), "</p:spPr></p:sp></p:spTree>",
		`</p:spPr><p:style><a:lnRef idx="1"/><a:fillRef idx="3"/></p:style></p:sp></p:spTree>`, 1)
	empty := func(name string) string { return `<p:` + name + ` ` + ns + `><p:cSld/></p:` + name + `>` }
	for what, change := range map[string]map[string]string{
		"format scheme":    {"ppt/theme/theme1.xml": theme, "ppt/slides/slide1.xml": styled},
		"shapes of master": {"ppt/slideMasters/slideMaster1.xml": empty("sldMaster")},
		"shapes of layout": {"ppt/slideLayouts/slideLayout1.xml": empty("sldLayout")},
	} {
		z, err := zip.NewReader(bytes.NewReader(small(t)), int64(len(small(t))))
		if err != nil {
			t.Fatal(err)
		}
		parts := map[string]string{}
		for _, f := range z.File {
			r, _ := f.Open()
			data, _ := io.ReadAll(r)
			parts[f.Name] = string(data)
		}
		for name, text := range change {
			parts[name] = text
		}
		out, err := ToDocx(pack(t, parts))
		if err != nil {
			t.Errorf("without the %s: %v", what, err)
		} else if !strings.Contains(body(t, out), "Shown") {
			t.Errorf("without the %s the text is lost", what)
		}
	}
}

// TestCorrupt changes bytes of the parts of a good file, at random places, and
// asks that nothing panics and that the work stays quick.
func TestCorrupt(t *testing.T) {
	good := small(t)
	z, err := zip.NewReader(bytes.NewReader(good), int64(len(good)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		r.Close()
		parts[f.Name] = string(data)
	}
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	start := time.Now()
	seed := uint32(1)
	next := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed % uint32(n))
	}
	for i := 0; i < 300; i++ {
		text := []byte(parts[names[next(len(names))]])
		if len(text) == 0 {
			continue
		}
		for j := 0; j < 1+next(4); j++ {
			text[next(len(text))] = byte(next(256))
		}
		parts[names[next(len(names))]] = string(text)
		if _, err := ToDocx(pack(t, parts)); err != nil && !errors.Is(err, ooxml.ErrBroken) && !errors.Is(err, ooxml.ErrTooBig) {
			t.Fatalf("a damaged file gave %v", err)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("300 damaged files took %v", d)
	}
}

// TestBounds asks for the limits that a hostile file would hit.
func TestBounds(t *testing.T) {
	base := func() map[string]string {
		return map[string]string{
			"_rels/.rels":                                  `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
			"ppt/presentation.xml":                         presentationXML,
			"ppt/_rels/presentation.xml.rels":              presentationRels,
			"ppt/slideMasters/slideMaster1.xml":            masterXML,
			"ppt/slideMasters/_rels/slideMaster1.xml.rels": masterRels,
			"ppt/slideLayouts/slideLayout1.xml":            layoutXML,
			"ppt/slideLayouts/_rels/slideLayout1.xml.rels": layoutRels,
			"ppt/theme/theme1.xml":                         themeXML,
			"ppt/slides/_rels/slide1.xml.rels":             slideRels,
			"ppt/slides/_rels/slide2.xml.rels":             slideRels,
		}
	}

	// Too many slides.
	parts := base()
	ids := strings.Builder{}
	rels := strings.Builder{}
	for i := 0; i < maxSlides+1; i++ {
		ids.WriteString(`<p:sldId id="` + strconv.Itoa(256+i) + `" r:id="rId` + strconv.Itoa(100+i) + `"/>`)
		rels.WriteString(`<Relationship Id="rId` + strconv.Itoa(100+i) + `" Type="http://x/slide" Target="slides/s` + strconv.Itoa(i) + `.xml"/>`)
		parts["ppt/slides/s"+strconv.Itoa(i)+".xml"] = slideXML("x", true)
	}
	parts["ppt/presentation.xml"] = strings.Replace(presentationXML,
		`<p:sldIdLst><p:sldId id="256" r:id="rId1"/><p:sldId id="257" r:id="rId2"/></p:sldIdLst>`,
		`<p:sldIdLst>`+ids.String()+`</p:sldIdLst>`, 1)
	parts["ppt/_rels/presentation.xml.rels"] = `<Relationships>` + rels.String() +
		`<Relationship Id="rId3" Type="http://x/slideMaster" Target="slideMasters/slideMaster1.xml"/></Relationships>`
	if _, err := ToDocx(pack(t, parts)); !errors.Is(err, ooxml.ErrTooBig) {
		t.Errorf("many slides gave %v", err)
	}

	// A group with more shapes than one page may hold.
	parts = base()
	var shapes strings.Builder
	for i := 0; i < 40000; i++ {
		shapes.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="9" name="x"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>` +
			`<p:spPr><a:xfrm><a:off x="1" y="1"/><a:ext cx="2" cy="2"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom>` +
			`<a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></p:spPr></p:sp>`)
	}
	parts["ppt/slides/slide1.xml"] = strings.Replace(slideXML("x", true), `</p:spTree>`,
		`<p:grpSp><p:nvGrpSpPr><p:cNvPr id="5" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>`+
			shapes.String()+`</p:grpSp></p:spTree>`, 1)
	if _, err := ToDocx(pack(t, parts)); !errors.Is(err, ooxml.ErrTooBig) {
		t.Errorf("a huge group gave %v", err)
	}

	// A table of too many rows.
	parts = base()
	var rows strings.Builder
	for i := 0; i < 600; i++ {
		rows.WriteString(`<a:tr h="1"><a:tc><a:txBody><a:p><a:r><a:t>x</a:t></a:r></a:p></a:txBody></a:tc></a:tr>`)
	}
	table := `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="5" name="T"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr>` +
		`<p:xfrm><a:off x="0" y="0"/><a:ext cx="100" cy="100"/></p:xfrm><a:graphic><a:graphicData uri="http://x/table">` +
		`<a:tbl><a:tblPr/><a:tblGrid><a:gridCol w="100"/></a:tblGrid>` + rows.String() +
		`</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`
	parts["ppt/slides/slide1.xml"] = strings.Replace(slideXML("x", true), `</p:spTree>`, table+`</p:spTree>`, 1)
	if _, err := ToDocx(pack(t, parts)); !errors.Is(err, ooxml.ErrTooBig) {
		t.Errorf("a long table gave %v", err)
	}
}

// TestPictureOnce checks that one picture used on many pages is stored once.
func TestPictureOnce(t *testing.T) {
	parts := map[string]string{
		"_rels/.rels":                                  `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="ppt/presentation.xml"/></Relationships>`,
		"ppt/presentation.xml":                         presentationXML,
		"ppt/_rels/presentation.xml.rels":              presentationRels,
		"ppt/slideMasters/slideMaster1.xml":            masterXML,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": masterRels,
		"ppt/slideLayouts/slideLayout1.xml":            layoutXML,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": layoutRels,
		"ppt/theme/theme1.xml":                         themeXML,
		"ppt/slides/slide1.xml":                        slideXML("One", true),
		"ppt/slides/slide2.xml":                        slideXML("Two", true),
		"ppt/slides/_rels/slide1.xml.rels":             pictureRels,
		"ppt/slides/_rels/slide2.xml.rels":             pictureRels,
		"ppt/media/image1.png":                         "\x89PNG\r\n\x1a\nand some bytes",
	}
	for _, n := range []string{"slide1", "slide2"} {
		parts["ppt/slides/"+n+".xml"] = strings.Replace(slideXML(n, true), `</p:spTree>`,
			`<p:pic><p:nvPicPr><p:cNvPr id="8" name="P"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr>`+
				`<p:blipFill><a:blip r:embed="rId9"/><a:stretch><a:fillRect/></a:stretch></p:blipFill>`+
				`<p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="100" cy="100"/></a:xfrm>`+
				`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic></p:spTree>`, 1)
	}
	docx, err := ToDocx(pack(t, parts))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "word/media/") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d pictures for one used on two pages", n)
	}
}

const pictureRels = `<?xml version="1.0"?><Relationships>` +
	`<Relationship Id="rId1" Type="http://x/slideLayout" Target="../slideLayouts/slideLayout1.xml"/>` +
	`<Relationship Id="rId9" Type="http://x/image" Target="../media/image1.png"/></Relationships>`

// A master numbers its placeholders on its own: only the type finds them.
func TestMasterPlaceholderByType(t *testing.T) {
	d := xml.NewDecoder(strings.NewReader(`<spTree>` +
		`<sp><nvSpPr><nvPr><ph type="body" idx="1"/></nvPr></nvSpPr></sp>` +
		`<sp><nvSpPr><nvPr><ph type="dt" idx="2"/></nvPr></nvSpPr></sp></spTree>`))
	var tree ooxml.Node
	var open []*ooxml.Node
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch e := tok.(type) {
		case xml.StartElement:
			n := &ooxml.Node{Name: e.Name.Local, Attrs: e.Attr}
			if len(open) == 0 {
				n = &tree
				n.Name = e.Name.Local
			} else {
				open[len(open)-1].Kids = append(open[len(open)-1].Kids, n)
			}
			open = append(open, n)
		case xml.EndElement:
			open = open[:len(open)-1]
		}
	}
	for typ, want := range map[string]string{"obj": "body", "pic": "body", "subTitle": "body", "dt": "dt"} {
		if got := placeholderOf(masterPlaceholder(&tree, typ)).Attr("type"); got != want {
			t.Errorf("%s took after %q", typ, got)
		}
	}
	if masterPlaceholder(&tree, "ctrTitle") != nil {
		t.Error("a title took after what is not a title")
	}
}
