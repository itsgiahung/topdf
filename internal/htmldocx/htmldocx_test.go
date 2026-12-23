package htmldocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

func docx(chunk string) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, p := range [][2]string{
		{"[Content_Types].xml", `<Types/>`},
		{"word/document.xml", `<w:document xmlns:w="w" xmlns:r="r"><w:body><w:altChunk r:id="c1"/><w:sectPr/></w:body></w:document>`},
		{"word/_rels/document.xml.rels", `<Relationships><Relationship Id="c1" Type="http://x/aFChunk" Target="/word/page.mht"/></Relationships>`},
		{"word/page.mht", chunk},
	} {
		w, _ := z.Create(p[0])
		_, _ = w.Write([]byte(p[1]))
	}
	_ = z.Close()
	return out.Bytes()
}

// expand gives the main part, checked to be XML.
func expand(t *testing.T, chunk string) string {
	t.Helper()
	out, err := Expand(docx(chunk))
	if err != nil {
		t.Fatalf("%.60q: %v", chunk, err)
	}
	f, err := ooxml.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := f.Part("word/document.xml")
	for d := xml.NewDecoder(bytes.NewReader(body)); ; {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("%v in %.500s", err, body)
		}
	}
	return string(body)
}

const mht = "MIME-Version: 1.0\nContent-Type: multipart/related;\n  type=\"text/html\";\n  boundary=\"----=part\"\n\n\n" +
	"------=part\nContent-Type: text/html;\n  charset=\"utf-8\"\nContent-Transfer-Encoding: quoted-printable\n\n"

func TestPages(t *testing.T) {
	for name, c := range map[string]struct {
		chunk string
		want  []string
	}{
		"headers over two lines, a bare =": {mht + "<meta charset=\"utf-8\"><p>C=E1=BB=99ng h=C3=B2a x=C3=A3 =\nh=E1=BB=99i\n------=part--",
			[]string{"Cộng hòa xã hội"}},
		"not XML":   {"<p>một&nbsp;hai<p>ba<br>bốn & năm", []string{"một\u00a0hai", ">ba<", "<w:br/>", "bốn &amp; năm"}},
		"old bytes": {`<meta charset="windows-1258"><p>` + "\xd0\xf4ng", []string{"Đông"}},
		"text":      {"dòng một\ndòng hai", []string{"dòng một", "<w:br/>", "dòng hai"}},
		"css": {`<style>/* x */ body, p {font: x} body{font-family:'Arial', serif;font-size:14pt} .giua{text-align:center;color:#f00}</style><p class="giua"><b>A</b></p>`,
			[]string{`w:ascii="Arial"`, `<w:sz w:val="28"/>`, `<w:jc w:val="center"/>`, `<w:color w:val="FF0000"/>`, `<w:b/>`}},
		"lists":      {`<ol start="3"><li>ba<li>bốn<ul><li>chấm</ul></ol>`, []string{">3.<", ">4.<", ">•<", `w:left="1440"`}},
		"loose text": {`<body>một<div>hai</div>ba`, []string{">một<", ">hai<", ">ba<"}},
		"cells": {`<table border=1><tr><th rowspan=2>A<td colspan=2>B<tr><td>C<td style="border:2px solid blue;background:yellow">D</table>`,
			[]string{`<w:vMerge w:val="restart"/>`, `<w:vMerge/>`, `<w:gridSpan w:val="2"/>`, `w:sz="12" w:space="0" w:color="0000FF"`, `w:fill="FFFF00"`, `<w:tblBorders>`}},
		"row colour": {`<table><tr style="background:#d9e2f3"><td>A</table>`, []string{`w:fill="D9E2F3"`}},
		"pages":      {`<p>một<br style="page-break-before: always"><p>hai`, []string{`<w:pageBreakBefore/>`}},
		"picture":    {`<p><img src="x" alt="Chữ ký">`, []string{"[Chữ ký]"}},
	} {
		got := expand(t, c.chunk)
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in %s", name, want, got)
			}
		}
	}
	if got := expand(t, `<p>x<script>alert(1)</script><span style="display:none">y</span>`); strings.Contains(got, "alert") || strings.Contains(got, ">y<") {
		t.Errorf("what does not show is printed: %s", got)
	}
	if got := expand(t, `<style>table.kd td{border:1px solid black}</style><table><tr><td>a</table><table class="x kd"><tr><td>b</table>`); strings.Count(got, "<w:tcBorders>") != 1 {
		t.Errorf("a rule for one table reaches the other: %s", got)
	}
	if got := expand(t, `<p>a<p style="margin:40pt 0">b <span style="margin:0in">c</span><p>d`); strings.Contains(got, `w:before="800"`) {
		t.Errorf("margins of a span: %s", got)
	}
	if got := expand(t, "<p>a</p>\n<p><br></p>\n<p>b<br></p>"); strings.Count(got, "<w:p>") != 3 || strings.Contains(got, "<w:br/>") {
		t.Errorf("empty line: %s", got)
	}
}

// Nothing is left out without a word.
// A Word file inside a Word file gives its paragraphs, unless they need other
// parts of it, such as pictures or list numbers.
func TestWordInside(t *testing.T) {
	inner := func(body string) string {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		w, _ := z.Create("word/document.xml")
		w.Write([]byte(`<w:document xmlns:w="w"><w:body>` + body + `<w:sectPr/></w:body></w:document>`))
		z.Close()
		return out.String()
	}
	out, err := Expand(docx(inner(`<w:p><w:r><w:t>ANNEX</w:t></w:r></w:p>`)))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := ooxml.Open(out)
	if body, _ := f.Part(document); !bytes.Contains(body, []byte("ANNEX")) || bytes.Contains(body, []byte("altChunk")) {
		t.Errorf("%s", body)
	}
	for _, body := range []string{`<w:p><w:r><w:drawing><a:blip r:embed="x"/></w:drawing></w:r></w:p>`, `<w:p><w:pPr><w:numPr/></w:pPr></w:p>`} {
		if _, err := Expand(docx(inner(body))); !errors.Is(err, ErrKind) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestRefused(t *testing.T) {
	for _, chunk := range []string{"PK\x03\x04", `{\rtf1 a}`, "MIME-Version: 1.0\nContent-Type: image/png\n\nx"} {
		if _, err := Expand(docx(chunk)); !errors.Is(err, ErrKind) {
			t.Errorf("%.20q: %v", chunk, err)
		}
	}
	if _, err := Expand([]byte("no zip")); err == nil {
		t.Error("no error")
	}
}

func TestHostile(t *testing.T) {
	for name, chunk := range map[string]string{
		"deep":        strings.Repeat("<div>", 100000) + "a",
		"deep tables": strings.Repeat("<table><tr><td>", 400) + "a",
		"wide":        "<table>" + strings.Repeat("<tr><td rowspan=1000 colspan=1000>a", 20000),
		"many cells":  "<table>" + strings.Repeat("<tr>"+strings.Repeat("<td>", 60), 30000),
		"long style":  "<style>" + strings.Repeat("b{color:red}", 200000) + "</style>" + strings.Repeat("<b class='a a a a a a a a'>a", 400),
		"deep rules":  "<style>" + strings.Repeat("i b u{color:red}", 300) + "</style>" + strings.Repeat("<b>", 300) + strings.Repeat("<u>a</u>", 50000),
		"odd lengths": `<p style="margin:1e300px -5em NaNpt;font-size:1e9pt;line-height:NaN;width:-1%;text-indent:Infpx">a<table width="1e99%"><td>a`,
		"many items":  "<ol>" + strings.Repeat("<li>a", 20000),
		"no end":      mht,
		"nested":      strings.Repeat("Content-Type: multipart/mixed; boundary=a\n\n--a\n", 5000),
		"controls":    "<p>\x00\x01\x0b\ufffe]]>",
	} {
		one := time.Now()
		_, err := Expand(docx(chunk)) // an error is fine, a crash or a wait is not
		t.Log(name, time.Since(one), err)
		if took := time.Since(one); took > 15*time.Second {
			t.Errorf("%s: %v (%v)", name, took, err)
		}
	}
	expand(t, "<p>\x00\x01\x0b\ufffe]]>")
}

// Words of a paragraph that wraps around a diagram must not be lost.
func TestWrappedDiagram(t *testing.T) {
	anchor := func(wrap string) string {
		return `<w:r><w:drawing><wp:anchor>` + wrap + `<a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/diagram"/></wp:anchor></w:drawing></w:r>`
	}
	text := `<w:r><w:t>words</w:t></w:r>`
	got, moved := ownDiagrams([]byte(`<w:body><w:p><w:pPr/>` + text + anchor("<wp:wrapSquare/>") + text + `</w:p></w:body>`))
	want := `<w:body><w:p>` + anchor("<wp:wrapSquare/>") + `</w:p><w:p><w:pPr/>` + text + text + `</w:p></w:body>`
	if !moved || string(got) != want {
		t.Errorf("%s", got)
	}
	for _, same := range []string{`<w:p>` + text + anchor("<wp:wrapNone/>") + `</w:p>`, `<w:p>` + anchor("<wp:wrapSquare/>") + `</w:p>`, `<wp:anchor`, ""} {
		if got, moved := ownDiagrams([]byte(same)); moved || string(got) != same {
			t.Errorf("%q became %q", same, got)
		}
	}
}
