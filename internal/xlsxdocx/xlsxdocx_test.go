package xlsxdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math/rand"
	"path"
	"regexp"
	"strings"
	"testing"
	"time"
)

type parts map[string]string

// workbook makes a file of one sheet; more parts may replace the usual ones.
func workbook(sheet string, more parts) []byte {
	all := parts{
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="S" sheetId="1" r:id="r1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="r1" Type="x/worksheet" Target="worksheets/s1.xml"/><Relationship Id="r2" Type="x/worksheet" Target="worksheets/s2.xml"/></Relationships>`,
		"xl/worksheets/s1.xml":       `<worksheet xmlns:r="r">` + sheet + `</worksheet>`,
		"xl/styles.xml": `<styleSheet><fonts><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><color rgb="FF0000FF"/><name val="Calibri"/></font></fonts>
<fills><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFFFEE00"/></patternFill></fill></fills>
<borders><border/><border><left style="thin"><color rgb="FF00FF00"/></left></border></borders>
<cellXfs><xf/><xf numFmtId="4" fontId="1" fillId="1" borderId="1"/><xf><alignment horizontal="center" wrapText="1"/></xf></cellXfs>
<dxfs><dxf><font><color rgb="FF123456"/></font></dxf></dxfs></styleSheet>`,
	}
	for name, data := range more {
		all[name] = data
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, data := range all {
		w, _ := z.Create(name)
		_, _ = io.WriteString(w, data)
	}
	_ = z.Close()
	return out.Bytes()
}

// convert gives the bodies of the documents, after a look at their parts: all
// XML must be well formed, and what relationships name must be there.
func convert(t *testing.T, file []byte) (bodies []string) {
	t.Helper()
	return convertOn(t, file, 9, false)
}

func convertOn(t *testing.T, file []byte, paper int64, saving bool) (bodies []string) {
	t.Helper()
	docs, err := ToDocx(file, paper, saving)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range docs {
		z, err := zip.NewReader(bytes.NewReader(doc), int64(len(doc)))
		if err != nil {
			t.Fatal(err)
		}
		data := parts{}
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			data[f.Name] = string(raw)
			if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
				d := xml.NewDecoder(bytes.NewReader(raw))
				for err == nil {
					_, err = d.Token()
				}
				if err != io.EOF {
					t.Fatalf("%s: %v", f.Name, err)
				}
			}
		}
		for _, m := range regexp.MustCompile(`Target="([^"]+)"`).FindAllStringSubmatch(data["word/_rels/document.xml.rels"], -1) {
			if _, ok := data[path.Join("word", m[1])]; !ok {
				t.Errorf("%s is missing", m[1])
			}
		}
		bodies = append(bodies, data["word/document.xml"])
	}
	return bodies
}

func one(t *testing.T, sheet string, more parts) string {
	t.Helper()
	bodies := convert(t, workbook(sheet, more))
	if len(bodies) != 1 {
		t.Fatalf("%d documents, not one", len(bodies))
	}
	return bodies[0]
}

func str(ref, s string) string {
	return `<c r="` + ref + `" t="inlineStr"><is><t>` + s + `</t></is></c>`
}

func sections(body string) int { return strings.Count(body, "<w:sectPr") }

func check(t *testing.T, what, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("%s: no %s", what, w)
		}
	}
}

func TestCells(t *testing.T) {
	body := one(t, `<cols><col min="1" max="1" width="20" customWidth="1"/></cols><sheetData>
<row r="1" ht="40" customHeight="1">`+str("A1", "a &amp; b")+`<c r="B1" s="1"><v>1234.5</v></c><c r="C1" t="b"><v>1</v></c></row>
<row r="2" hidden="1">`+str("A2", "secret")+`</row>
<row r="3">`+str("A3", "merged")+`<c r="B3"/></row></sheetData><mergeCells><mergeCell ref="A3:B3"/></mergeCells>`, nil)
	check(t, "cells", body, "a &amp; b", "1,234.50", "TRUE", `w:val="800" w:hRule="exact"`, `w:fill="FFEE00"`, `w:color="00FF00"`, `<w:color w:val="0000FF"/>`, `<w:gridSpan w:val="2"/>`)
	if strings.Contains(body, "secret") {
		t.Error("a hidden row printed")
	}
	if !strings.Contains(body, `w:w="11906"`) {
		t.Error("not on A4, the usual paper here")
	}
}

func TestHiddenSheets(t *testing.T) {
	file := workbook(`<sheetData><row r="1">`+str("A1", "first")+`</row></sheetData>`, parts{
		"xl/workbook.xml":      `<workbook xmlns:r="r"><sheets><sheet name="A" state="hidden" r:id="r2"/><sheet name="B" r:id="r1"/></sheets></workbook>`,
		"xl/worksheets/s2.xml": `<worksheet><sheetData><row r="1">` + str("A1", "secret") + `</row></sheetData></worksheet>`,
	})
	body := convert(t, file)[0]
	if check(t, "sheets", body, "first"); strings.Contains(body, "secret") {
		t.Error("a hidden sheet printed")
	}
}

func TestPages(t *testing.T) {
	rows := func(n int) string {
		var b strings.Builder
		for r := 1; r <= n; r++ {
			fmt.Fprintf(&b, `<row r="%d">%s</row>`, r, str(fmt.Sprint("A", r), fmt.Sprintf("row%d.", r)))
		}
		return `<sheetData>` + b.String() + `</sheetData>`
	}
	names := func(text string) parts {
		return parts{"xl/workbook.xml": `<workbook xmlns:r="r"><sheets><sheet name="S" r:id="r1"/></sheets><definedNames>` + text + `</definedNames></workbook>`}
	}
	for _, c := range []struct {
		name, sheet string
		more        parts
		pages       int
		want        string
	}{
		{"three pages", rows(140), nil, 3, "row140."},
		{"a break", rows(10) + `<rowBreaks><brk id="4" man="1"/></rowBreaks>`, nil, 2, "row10."},
		{"fitted", `<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>` + rows(150) + `<pageSetup fitToWidth="1" fitToHeight="1"/>`, nil, 1, "row150."},
		{"half as big", rows(100) + `<pageSetup scale="50" orientation="landscape"/>`, nil, 2, `w:orient="landscape"`},
		{"an area", rows(100), names(`<definedName name="_xlnm.Print_Area" localSheetId="0">S!$A$5:$B$9</definedName>`), 1, "row9."},
		{"numbers", rows(60) + `<headerFooter><oddFooter>&amp;C&amp;P of &amp;N, &amp;A</oddFooter></headerFooter>`, nil, 2, "2 of 2, S"},
	} {
		body := one(t, c.sheet, c.more)
		if check(t, c.name, body, c.want); sections(body) != c.pages {
			t.Errorf("%s: %d pages, not %d", c.name, sections(body), c.pages)
		}
	}
	body := one(t, rows(100), names(`<definedName name="_xlnm.Print_Titles" localSheetId="0">S!$1:$2</definedName>`))
	if n := strings.Count(body, "row2."); n != sections(body) || n < 2 {
		t.Errorf("the title rows are on %d of %d pages", n, sections(body))
	}
	// A merged range over two pages shows on each the part of its text there.
	body = one(t, `<sheetData><row r="1">`+str("A1", "from here on to the other page")+`</row></sheetData><mergeCells><mergeCell ref="A1:B9"/></mergeCells>`+
		`<rowBreaks><brk id="4" man="1"/></rowBreaks><colBreaks><brk id="1" man="1"/></colBreaks>`, nil)
	if sections(body) != 4 {
		t.Errorf("the merged range is on %d pages", sections(body))
	}
	check(t, "a part on each page", body, ">from here <", ">on to the o<")
}

// Excel prints blank pages before the last one that holds something, and takes a
// cell with an empty text or a white fill for something.
func TestBlankPages(t *testing.T) {
	white := parts{"xl/styles.xml": `<styleSheet><fonts><font/></fonts><fills><fill/><fill/><fill><patternFill patternType="solid"><fgColor rgb="FFFFFFFF"/></patternFill></fill></fills><borders><border/></borders><cellXfs><xf/><xf fillId="2" applyFill="1"/></cellXfs></styleSheet>`}
	for name, c := range map[string]struct {
		row   string
		more  parts
		pages int
	}{
		"nothing":       {`<row r="130"><c r="A130"/></row>`, nil, 1},
		"an empty text": {`<row r="130"><c r="A130" t="str"><f>""</f><v></v></c></row>`, nil, 3},
		"a white fill":  {`<row r="130"><c r="A130" s="1"/></row>`, white, 3},
	} {
		body := one(t, `<sheetData><row r="1">`+str("A1", "x")+`</row>`+c.row+`</sheetData>`, c.more)
		if sections(body) != c.pages {
			t.Errorf("%s: %d pages, not %d", name, sections(body), c.pages)
		}
		saved := convertOn(t, workbook(`<sheetData><row r="1">`+str("A1", "x")+`</row>`+c.row+`<row r="260">`+str("A260", "y")+`</row></sheetData>`, c.more), 9, true)[0]
		if check(t, name, saved, ">y<"); sections(saved) != 2 {
			t.Errorf("%s: %d pages, not the 2 with something on them", name, sections(saved))
		}
	}
}

func TestPaper(t *testing.T) {
	for _, c := range []struct {
		setup string
		paper int64
		want  string
	}{{"", 9, `w:w="11906"`}, {"", 1, `w:w="12240"`}, {`<pageSetup paperSize="9"/>`, 1, `w:w="11906"`}} {
		body := convertOn(t, workbook(`<sheetData><row r="1">`+str("A1", "x")+`</row></sheetData>`+c.setup, nil), c.paper, false)[0]
		check(t, "paper", body, c.want)
	}
}

// What of a drawing goes on on the next page is not drawn into the margin.
func TestDrawingCutAtPage(t *testing.T) {
	sheet := `<sheetData><row r="1">` + str("A1", "x") + `</row></sheetData><colBreaks><brk id="1" man="1"/></colBreaks><drawing r:id="d"/>`
	more := parts{
		"xl/worksheets/_rels/s1.xml.rels": `<Relationships><Relationship Id="d" Type="x/drawing" Target="../drawings/d.xml"/></Relationships>`,
		"xl/drawings/d.xml":               `<xdr:wsDr xmlns:xdr="x" xmlns:a="a"><xdr:absoluteAnchor><xdr:pos x="127000" y="127000"/><xdr:ext cx="1270000" cy="254000"/><xdr:sp><xdr:spPr><a:prstGeom prst="ellipse"/><a:solidFill><a:srgbClr val="ABCDEF"/></a:solidFill></xdr:spPr></xdr:sp><xdr:clientData/></xdr:absoluteAnchor></xdr:wsDr>`,
	}
	body := one(t, sheet, more)
	if n, w := strings.Count(body, "ABCDEF"), strings.Count(body, `val="FFFFFF"`); n != 2 || w != 2 {
		t.Errorf("drawn %d times with %d covers", n, w)
	}
}

func TestConditions(t *testing.T) {
	body := one(t, `<sheetData><row r="1"><c r="A1"><v>5</v></c><c r="B1"><v>50</v></c></row></sheetData>
<conditionalFormatting sqref="A1:B1"><cfRule type="cellIs" dxfId="0" priority="1" operator="greaterThan"><formula>10</formula></cfRule></conditionalFormatting>
<conditionalFormatting sqref="A1"><cfRule type="expression" dxfId="0" priority="2"><formula>AND(A1&gt;9,A1&gt;8,A1&gt;7,A1&gt;6)</formula></cfRule></conditionalFormatting>`, nil)
	if n := strings.Count(body, "123456"); n != 1 {
		t.Errorf("%d cells have the colour of the rule, not 1", n)
	}
}

// Programs that write files without opening them leave the results out.
func TestMissingResults(t *testing.T) {
	cell := func(ref, formula string) string { return `<c r="` + ref + `"><f>` + formula + `</f></c>` }
	body := one(t, `<sheetData><row r="1"><c r="A1"><v>20</v></c><c r="B1"><v>22</v></c>`+cell("C1", "D1*10")+cell("D1", "SUM(A1:B1,100)")+
		cell("E1", "E1+1")+cell("F1", "SUBTOTAL(109,A1:B1)")+cell("G1", "NOSUCH(1)")+cell("H1", `IF(A1&gt;B1,"more","less")`)+`</row></sheetData>`, nil)
	check(t, "results", body, ">142<", ">1420<", ">42<", ">less<", ">1<")
	if strings.Contains(body, "NOSUCH") {
		t.Error("an unknown formula printed")
	}
}

const drawn = `<xdr:wsDr xmlns:xdr="x" xmlns:a="a" xmlns:r="r" xmlns:c="c"><xdr:twoCellAnchor><xdr:from><xdr:col>1</xdr:col><xdr:row>1</xdr:row></xdr:from><xdr:to><xdr:col>4</xdr:col><xdr:row>9</xdr:row></xdr:to>%s<xdr:clientData/></xdr:twoCellAnchor></xdr:wsDr>`

func TestDrawings(t *testing.T) {
	with := func(node string) parts {
		return parts{
			"xl/worksheets/_rels/s1.xml.rels": `<Relationships><Relationship Id="d" Type="x/drawing" Target="../drawings/d.xml"/></Relationships>`,
			"xl/drawings/d.xml":               fmt.Sprintf(drawn, node),
			"xl/drawings/_rels/d.xml.rels":    `<Relationships><Relationship Id="c" Type="x/chart" Target="../charts/c.xml"/></Relationships>`,
			"xl/charts/c.xml":                 `<c:chartSpace xmlns:c="c"><c:chart><c:plotArea><c:barChart><c:ser><c:cat><c:strRef><c:f>S!$A$1:$A$2</c:f></c:strRef></c:cat><c:val><c:numRef><c:f>'S'!$B$1:$B$2</c:f></c:numRef></c:val></c:ser></c:barChart></c:plotArea></c:chart></c:chartSpace>`,
		}
	}
	sheet := `<sheetData><row r="1">` + str("A1", "Pens") + `<c r="B1"><v>7</v></c></row><row r="2">` + str("A2", "Ink") + `<c r="B2"><v>9</v></c></row></sheetData><drawing r:id="d"/>`
	body := one(t, sheet, with(`<xdr:sp><xdr:spPr><a:prstGeom prst="ellipse"/><a:solidFill><a:srgbClr val="ABCDEF"/></a:solidFill></xdr:spPr><xdr:txBody><a:p><a:r><a:t>inside</a:t></a:r></a:p></xdr:txBody></xdr:sp>`))
	check(t, "shape", body, "ellipse", "ABCDEF", "inside")

	file := workbook(sheet, with(`<xdr:graphicFrame><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart r:id="c"/></a:graphicData></a:graphic></xdr:graphicFrame>`))
	docs, err := ToDocx(file, 9, false)
	if err != nil {
		t.Fatal(err)
	}
	z, _ := zip.NewReader(bytes.NewReader(docs[0]), int64(len(docs[0])))
	for _, f := range z.File {
		if strings.Contains(f.Name, "chart") && strings.HasSuffix(f.Name, ".xml") {
			r, _ := f.Open()
			raw, _ := io.ReadAll(r)
			check(t, "chart without a copy of its values", string(raw), "<c:v>Pens</c:v>", "<c:v>9</c:v>")
			return
		}
	}
	t.Error("no chart")
}

// Excel anchors a shape lying on its side by the box one sees, not by its own.
func TestShapeOnItsSide(t *testing.T) {
	size := regexp.MustCompile(`<wp:extent cx="(\d+)" cy="(\d+)"`)
	extent := func(rot string) []string {
		body := one(t, `<sheetData/><drawing r:id="d"/>`, parts{
			"xl/worksheets/_rels/s1.xml.rels": `<Relationships><Relationship Id="d" Type="x/drawing" Target="../drawings/d.xml"/></Relationships>`,
			"xl/drawings/d.xml":               fmt.Sprintf(drawn, `<xdr:sp><xdr:spPr><a:xfrm rot="`+rot+`"/><a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="ABCDEF"/></a:solidFill></xdr:spPr></xdr:sp>`),
		})
		m := size.FindStringSubmatch(body)
		if m == nil {
			t.Fatal("no shape in ", body)
		}
		return m[1:]
	}
	flat, side := extent("0"), extent("5400000")
	if flat[0] != side[1] || flat[1] != side[0] || flat[0] == flat[1] {
		t.Errorf("standing %v, on its side %v", flat, side)
	}
}

// A file put into a sheet shows as the picture kept for it, which only the old
// drawing of the sheet places.
func TestEmbeddedObject(t *testing.T) {
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for shown, extra := range map[bool]string{true: "", false: "<x:PrintObject>False</x:PrintObject>"} {
		body := one(t, `<sheetData/><legacyDrawing r:id="v"/>`, parts{
			"xl/worksheets/_rels/s1.xml.rels": `<Relationships><Relationship Id="v" Type="x/vmlDrawing" Target="../drawings/v.vml"/></Relationships>`,
			"xl/drawings/v.vml": `<xml xmlns:v="v" xmlns:o="o" xmlns:x="x"><v:shape id="s"><v:imagedata o:relid="p"/><x:ClientData ObjectType="Pict">` +
				extra + `<x:Anchor>1, 0, 2, 0, 3, 0, 5, 0</x:Anchor></x:ClientData></v:shape></xml>`,
			"xl/drawings/_rels/v.vml.rels": `<Relationships><Relationship Id="p" Type="x/image" Target="../media/p.png"/></Relationships>`,
			"xl/media/p.png":               pic.String(),
		})
		if strings.Contains(body, "<a:blip ") != shown {
			t.Errorf("printed %v, want %v: %s", !shown, shown, body)
		}
	}
}

// One page wide and as many tall as needed: the page breaks still count.
func TestBreaksWhenFittedWide(t *testing.T) {
	file := workbook(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr><sheetData><row r="1"><c r="A1"><v>1</v></c></row><row r="2"><c r="A2"><v>2</v></c></row></sheetData>`+
		`<pageSetup fitToHeight="0"/><rowBreaks><brk id="1"/></rowBreaks>`, nil)
	docs, err := ToDocx(file, 9, false)
	if err != nil {
		t.Fatal(err)
	}
	s := convert(t, file)
	if len(docs) != 1 || strings.Count(s[0], "<w:sectPr")+strings.Count(s[0], `w:type="page"`)+strings.Count(s[0], "<w:pageBreakBefore") < 2 {
		t.Errorf("no second page: %s", s[0])
	}
}

func TestPassword(t *testing.T) {
	if _, err := ToDocx([]byte("\xd0\xcf\x11\xe0 and so on"), 9, false); !errors.Is(err, ErrPassword) {
		t.Error(err)
	}
}

// A sheet of many cells becomes several documents, and no cell is lost.
func TestManyDocuments(t *testing.T) {
	var b strings.Builder
	for r := 1; r <= 5000; r++ {
		fmt.Fprintf(&b, `<row r="%d">`, r)
		for c := range 6 {
			fmt.Fprintf(&b, `<c r="%c%d"><v>%d</v></c>`, 'A'+c, r, r)
		}
		b.WriteString(`</row>`)
	}
	bodies := convert(t, workbook(`<sheetData>`+b.String()+`</sheetData>`, nil))
	texts := 0
	for _, body := range bodies {
		texts += strings.Count(body, "<w:t ")
	}
	if len(bodies) < 3 || texts != 30000 {
		t.Errorf("%d documents with %d cells", len(bodies), texts)
	}
}

func calm(t *testing.T, what string, file []byte, most time.Duration) {
	t.Helper()
	start := time.Now()
	docs, err := ToDocx(file, 9, false)
	if err == nil && len(docs) == 0 {
		t.Errorf("%s: neither a document nor an error", what)
	}
	if d := time.Since(start); d > most {
		t.Errorf("%s took %v", what, d)
	}
}

const everything = `<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr><sheetFormatPr defaultRowHeight="15"/><cols><col min="1" max="3" width="12"/></cols>
<sheetData><row r="1" ht="20" s="1"><c r="A1" s="1"><v>3.14</v></c><c r="B1" t="str"><f>A1&amp;"x"</f><v>text</v></c></row><row r="2"><c r="C2" s="2"><f>SUM(A1:B1)</f></c></row></sheetData>
<mergeCells><mergeCell ref="A2:B3"/></mergeCells><conditionalFormatting sqref="A1:C9"><cfRule type="colorScale" priority="1"><colorScale><cfvo type="min"/><cfvo type="max"/><color rgb="FFFF0000"/><color rgb="FF00FF00"/></colorScale></cfRule><cfRule type="expression" dxfId="0" priority="2"><formula>MOD(ROW(),2)=0</formula></cfRule></conditionalFormatting>
<printOptions gridLines="1"/><pageMargins left="0.5" right="0.5" top="0.5" bottom="0.5" header="0.3" footer="0.3"/><pageSetup paperSize="9" fitToHeight="2"/><headerFooter><oddHeader>&amp;L&amp;"Arial,Bold"&amp;12a&amp;R&amp;D</oddHeader></headerFooter><rowBreaks><brk id="1"/></rowBreaks>`

// Damage goes into the parts too, as a broken zip is refused at the door.
func TestDamaged(t *testing.T) {
	file := workbook(everything, nil)
	for n := range file {
		calm(t, fmt.Sprint("cut at ", n), file[:n], time.Second)
	}
	rnd := rand.New(rand.NewSource(5))
	odd := []string{"-1", "99999999999", "1e308", "", "0", "NaN", "A1:XFD1048576", "<", "\"", "\x00"}
	for i := range 3000 {
		text := []byte(everything)
		at := rnd.Intn(len(text))
		if i%2 == 0 {
			text[at] = byte(rnd.Intn(256))
		} else if nums := regexp.MustCompile(`"[^"<>]*"`).FindAllIndex(text, -1); true {
			m := nums[rnd.Intn(len(nums))]
			text = []byte(string(text[:m[0]+1]) + odd[rnd.Intn(len(odd))] + string(text[m[1]-1:]))
		}
		calm(t, string(text), workbook(string(text), nil), 5*time.Second)
	}
}

func TestBombs(t *testing.T) {
	one := `<sheetData><row r="1"><c r="A1"><v>1</v></c></row>%s</sheetData>`
	repeat := func(n int, format string) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			b.WriteString(strings.ReplaceAll(format, "#", fmt.Sprint(i)))
		}
		return b.String()
	}
	for name, sheet := range map[string]string{
		"far corner":     fmt.Sprintf(one, `<row r="1048576"><c r="XFD1048576"><v>1</v></c></row>`),
		"merges":         fmt.Sprintf(one, "") + `<mergeCells>` + repeat(60000, `<mergeCell ref="A#:XFD1048576"/>`) + `</mergeCells>`,
		"breaks":         fmt.Sprintf(one, repeat(20000, `<row r="#"><c r="A#"><v>#</v></c></row>`)) + `<rowBreaks>` + repeat(20000, `<brk id="#"/>`) + `</rowBreaks>`,
		"long text":      fmt.Sprintf(one, `<row r="2">`+str("A2", strings.Repeat("word ", 2_000_000))+`</row>`),
		"rules":          fmt.Sprintf(one, repeat(3000, `<row r="#"><c r="A#"><v>#</v></c></row>`)) + repeat(3000, `<conditionalFormatting sqref="A1:XFD1048576"><cfRule type="duplicateValues" dxfId="0" priority="#"/></conditionalFormatting>`),
		"formulas":       fmt.Sprintf(one, repeat(20000, `<row r="#"><c r="A#"><f>SUM(A1:A20001)</f></c></row>`)),
		"long chain":     `<sheetData>` + repeat(50000, `<row r="#"><c r="B#"><f>OFF#</f></c><c r="A#"><f>SUM(A1:B99999)+B#</f></c></row>`) + `</sheetData>`,
		"deep brackets":  `<sheetData><row r="1"><c r="A1"><f>` + strings.Repeat("(", 200_000) + `</f></c></row></sheetData>`,
		"tiny scale":     fmt.Sprintf(one, repeat(30000, `<row r="#"><c r="A#"><v>#</v></c></row>`)) + `<pageSetup scale="0"/>`,
		"no room at all": fmt.Sprintf(one, "") + `<pageMargins left="90" right="90" top="90" bottom="90" header="1" footer="1"/>`,
	} {
		calm(t, name, workbook(sheet, nil), 20*time.Second)
	}
}
