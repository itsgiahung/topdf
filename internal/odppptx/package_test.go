package odppptx

import (
	"encoding/xml"
	"io"
	"path"
	"strings"
	"testing"
)

// big is a deck that uses most of what the package writes.
func big(t *testing.T) []byte {
	t.Helper()
	f := newFile()
	f.fonts = `<style:font-face style:name="F1" svg:font-family="Arial"/>`
	f.common = `<draw:gradient draw:name="G1" draw:style="linear" draw:start-color="#ff0000"` +
		` draw:end-color="#0000ff"/><draw:fill-image draw:name="I1" xlink:href="Pictures/p.png"/>` +
		`<text:list-style style:name="L1"><text:list-level-style-bullet text:level="1"` +
		` text:bullet-char="x"/></text:list-style>`
	f.autoS = layout("PM", "10in", "7.5in") + `<style:style style:name="DP"` +
		` style:family="drawing-page"><style:drawing-page-properties draw:fill="gradient"` +
		` draw:fill-gradient-name="G1"/></style:style>`
	f.autoC = solid("G", "#00ff00") + `<style:style style:name="TC" style:family="table-cell">` +
		`<style:table-cell-properties fo:border="0.05pt solid #ff0000"` +
		` fo:background-color="#00ff00"/></style:style>`
	f.masters = `<style:master-page style:name="Master" style:page-layout-name="PM">` +
		`<draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"/></style:master-page>`
	f.more = parts{"Pictures/p.png": "\x89PNG\r\n\x1a\n0123456789"}
	f.page(` draw:style-name="DP"`, frame(` draw:style-name="G"`,
		`<text:list text:style-name="L1"><text:list-item><text:p>One</text:p>`+
			`</text:list-item></text:list>`)+
		`<draw:frame svg:x="1in" svg:y="1in" svg:width="3in" svg:height="1in">`+
		`<draw:image xlink:href="Pictures/p.png"/></draw:frame>`+
		`<draw:frame svg:x="1in" svg:y="3in" svg:width="3in" svg:height="1in">`+
		`<table:table table:name="T"><table:table-column/>`+
		`<table:table-row><table:table-cell table:style-name="TC"><text:p>a</text:p>`+
		`</table:table-cell></table:table-row></table:table></draw:frame>`)
	f.page("", `<draw:rect draw:style-name="G" svg:width="1in" svg:height="1in"`+
		` draw:transform="rotate (45deg)"/>`)
	return f.zip(t)
}

// Every part of the result is XML that parses as strict XML.
func TestPartsParse(t *testing.T) {
	r := convert(t, big(t))
	for name, text := range r.parts {
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		d := xml.NewDecoder(strings.NewReader(text))
		d.Strict = true
		for {
			_, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s does not parse: %v", name, err)
			}
		}
	}
}

// Every relationship of the result leads to a part that is there.
func TestRelationshipsExist(t *testing.T) {
	r := convert(t, big(t))
	for name, text := range r.parts {
		if !strings.HasSuffix(name, ".rels") {
			continue
		}
		var doc struct {
			Rel []struct {
				Target string `xml:"Target,attr"`
				Mode   string `xml:"TargetMode,attr"`
			} `xml:"Relationship"`
		}
		if err := xml.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatalf("%s does not parse: %v", name, err)
		}
		from := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), ".rels"))
		for _, rel := range doc.Rel {
			if rel.Mode == "External" {
				t.Fatal("a relationship leads outside the package")
			}
			target := path.Join(path.Dir(from), rel.Target)
			if _, ok := r.parts[target]; !ok {
				t.Fatalf("%s names %s, which is not there", name, target)
			}
		}
	}
}

// Every slide says what it is in the content types.
func TestContentTypes(t *testing.T) {
	r := convert(t, big(t))
	types := r.part("[Content_Types].xml")
	for name := range r.parts {
		if !strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") ||
			strings.HasPrefix(name, "[") {
			continue
		}
		want(t, types, `PartName="/`+name+`"`)
	}
}

// The size of the paper is the size of the first page layout, in EMU.
func TestSizeIsTheFirstLayout(t *testing.T) {
	f := newFile()
	f.autoS = layout("PM", "21cm", "29.7cm")
	f.masters = `<style:master-page style:name="Master" style:page-layout-name="PM"/>`
	f.page("", "")
	// 21 cm is 7560000 EMU and 29.7 cm is 10692000 EMU.
	want(t, convert(t, f.zip(t)).part("ppt/presentation.xml"),
		`<p:sldSz cx="7560000" cy="10692000"/>`)
}
