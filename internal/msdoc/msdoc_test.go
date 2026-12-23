package msdoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
)

func sample(t *testing.T) []byte {
	data, err := os.ReadFile("testdata/thong-bao.doc")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestToDocx(t *testing.T) {
	docx, err := ToDocx(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		files[f.Name] = string(b)
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			for d := xml.NewDecoder(bytes.NewReader(b)); ; {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: %v", f.Name, err)
				}
			}
		}
	}
	all := ""
	for name, text := range files {
		if strings.HasPrefix(name, "word/") && strings.HasSuffix(name, ".xml") {
			all += text
		}
	}
	for what, want := range map[string]string{
		"text":        "Nguyễn Thị Ngọc Ánh",
		"colour":      `<w:color w:val="C00000"/>`,
		"justified":   `<w:jc w:val="both"/>`,
		"line height": `w:line="360" w:lineRule="auto"`,
		"merged down": `<w:vMerge w:val="restart"/>`,
		"merged wide": `<w:gridSpan w:val="3"/>`,
		"shading":     `w:fill="D9E2F3"`,
		"list":        `<w:lvlText w:val="%1.%2."/>`,
		"header":      "Công ty TNHH Thử Nghiệm",
		"page number": "NUMPAGES",
		"note":        "Chú thích cuối trang",
		"text box":    "Lưu ý quan trọng",
		"landscape":   `w:orient="landscape"`,
		"columns":     `<w:cols w:num="2"`,
		"tab":         `w:leader="dot"`,
		"floating":    "<wp:anchor",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("%s: %q is missing", what, want)
		}
	}
	pictures := 0
	for name := range files {
		if strings.HasPrefix(name, "word/media/") {
			pictures++
		}
	}
	if pictures != 2 {
		t.Errorf("%d pictures, want 2", pictures)
	}
}

func TestPassword(t *testing.T) {
	data := sample(t)
	at := bytes.Index(data, []byte{0xEC, 0xA5})
	data[at+11] |= 1
	if _, err := ToDocx(data); !errors.Is(err, ErrPassword) {
		t.Errorf("got %v", err)
	}
}

// Whatever a file holds, reading it ends, and soon.
func TestBrokenFiles(t *testing.T) {
	good := sample(t)
	for n := 0; n < len(good); n += 997 {
		_, _ = ToDocx(good[:n])
	}
	random := rand.New(rand.NewPCG(5, 2))
	for range 400 {
		bad := bytes.Clone(good)
		for range 1 + random.IntN(20) {
			bad[random.IntN(len(bad))] = byte(random.Uint32())
		}
		start := time.Now()
		_, _ = ToDocx(bad)
		if took := time.Since(start); took > 20*time.Second {
			t.Fatalf("took %v", took)
		}
	}
}

// The further options of a shape overrule what its anchor counts from, and
// shapes are stacked as the drawing lists them.
func TestShapePlace(t *testing.T) {
	d := &doc{}
	d.out = writer{links: map[string][]string{}, part: "document",
		shapes: map[int]shape{7: {kind: 1, order: 3, relV: 2, alignH: 3}}}
	got := d.floating(anchor{id: 7, right: 100, bottom: 100, flags: 2<<1 | 2<<3})
	for _, want := range []string{`relativeHeight="3"`, `relativeFrom="column"><wp:align>center</wp:align>`, `relativeFrom="page"><wp:posOffset>0<`} {
		if !strings.Contains(got, want) {
			t.Error(want, got)
		}
	}
}

// sprmTTextFlow turns the text of cells; a shape held to its character and line
// stands in the text, and keeps its room even when it draws nothing.
func TestTurnedCellsAndInlineShapes(t *testing.T) {
	r := readRow([]byte{0x08, 0xD6, 45, 0, 2,
		0, 0, 100, 0, 200, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0x29, 0x76, 0, 1, 3, 0,
		0x32, 0xD6, 6, 1, 2, 5, 3, 39, 0})
	if p := r.cells[1].pad; r.cells[0].pad != nil || len(p) != 2 || p["top"] != 39 || p["bottom"] != 39 {
		t.Fatalf("padding of one cell: %v", p)
	}
	if len(r.cells) != 2 || r.cells[0].flags>>2&7 != 3 || r.cells[1].flags != 0 {
		t.Fatalf("%+v", r.cells)
	}
	d := &doc{out: writer{shapes: map[int]shape{1: {relH: 4, relV: 4}}}}
	got := d.floating(anchor{id: 1, right: 1000, bottom: 500})
	if !strings.Contains(got, `<wp:inline`) || !strings.Contains(got, `cy="317500"`) {
		t.Fatal(got)
	}
}

// Borders, scaling and the raising of characters, a drop cap, and where a
// floating table stands.
func TestLooks(t *testing.T) {
	d := &doc{}
	c := char{}.apply(d, []byte{0x65, 0x68, 4, 1, 1, 0, 0x52, 0x48, 150, 0, 0x45, 0x48, 0xF5, 0xFF}, char{}).xml(d)
	p := para{}.apply(d, []byte{0x2C, 0x44, 0x19, 0}).xml(d, "")
	r := readRow([]byte{0x0D, 0x36, 0x60, 0x0E, 0x94, 0xF8, 0xFF, 0x0F, 0x94, 1, 0})
	for got, want := range map[string]string{
		c:             `<w:w w:val="150"/><w:position w:val="-11"/><w:sz w:val="0"/><w:bdr w:val="single" w:sz="4" w:space="0" w:color="000000"/>`,
		p:             `<w:framePr w:dropCap="drop" w:lines="3" `,
		r.where.xml(): ` w:vertAnchor="text" w:horzAnchor="margin" w:tblpXSpec="right" w:tblpY="0"`,
	} {
		if !strings.Contains(got, want) {
			t.Error(want, got)
		}
	}
}

func TestCheckBox(t *testing.T) {
	// The data of the mark: a picture header of 6 bytes, then FFData of a box
	// 12 points wide, named "a", never touched and ticked at the start.
	data := []byte{24, 0, 0, 0, 6, 0,
		0xFF, 0xFF, 0xFF, 0xFF, 1 | 25<<2, 1 << 2, 0, 0, 24, 0, 1, 0, 'a', 0, 0, 0, 1, 0}
	d := &doc{data: data, text: []rune{1, 0x15}, runs: []run{{0, char{data: true}}}}
	want := `<w:ffData><w:checkBox><w:size w:val="24"/><w:checked w:val="1"/></w:checkBox></w:ffData>`
	if got := d.checkBox(0, 2); got != want {
		t.Error(got)
	}
	for n := range data { // cut short anywhere, it is dropped or read, no more
		d.data = data[:n]
		d.checkBox(0, 2)
	}
}

// The options of a picture cut it: a quarter off the top, half off the right.
func TestCrop(t *testing.T) {
	var c crop
	c.read(0x100, 1<<14)
	c.read(0x103, 1<<15)
	c.read(0x104, 7) // another option
	if got := c.xml(); got != `<a:srcRect l="0" t="25000" r="50000" b="0"/>` {
		t.Error(got)
	}
}

// A tab follows a number, however much wider than its indent the number is.
func TestLongNumberKeepsTab(t *testing.T) {
	d := &doc{uses: []listUse{{id: 1}}, lists: map[int][]level{1: {{text: "Điều \x00.", paras: []byte{0x11, 0x84, 0x98, 0xFE}}}}}
	if got := d.numbering(); !strings.Contains(got, `<w:suff w:val="tab"/>`) {
		t.Error(got)
	}
}

// A group is drawn whole: its shapes at their places, a path of its own, and
// the arrow head of a line.
func TestGroup(t *testing.T) {
	rec := func(ver, instance, kind int, body ...[]byte) []byte {
		b := bytes.Join(body, nil)
		return append(le.AppendUint32(le.AppendUint16(le.AppendUint16(nil, uint16(ver|instance<<4)), uint16(kind)), uint32(len(b))), b...)
	}
	ints := func(vs ...int32) (b []byte) {
		for _, v := range vs {
			b = le.AppendUint32(b, uint32(v))
		}
		return b
	}
	option := func(id uint16, v uint32) []byte { return le.AppendUint32(le.AppendUint16(nil, id), v) }
	group := rec(15, 0, 0xF003,
		rec(15, 0, 0xF004, rec(1, 0, 0xF009, ints(100, 100, 300, 200)), rec(2, 0, 0xF00A, ints(7, 1))),
		rec(15, 0, 0xF004, rec(2, 32, 0xF00A, ints(8, 0x80)), rec(3, 2, 0xF00B, option(0x1D1, 2), option(0x1CB, 19050)), rec(0, 0, 0xF00F, ints(200, 150, 300, 200))),
		rec(15, 0, 0xF004, rec(2, 19, 0xF00A, ints(9, 0)), rec(3, 1, 0xF00B, option(0x1CB, 9525)), rec(0, 0, 0xF00F, ints(100, 100, 200, 200))))
	art := append(rec(15, 0, 0xF000), 0)
	art = append(art, rec(15, 0, 0xF002, rec(15, 0, 0xF003, rec(15, 0, 0xF004, rec(2, 0, 0xF00A, ints(1, 5))), group))...)
	d := &doc{table: append(make([]byte, 8), art...), main: make([]byte, 154+93*8)}
	le.PutUint32(d.main[154+50*8:], 8)
	le.PutUint32(d.main[154+50*8+4:], uint32(len(art)))
	d.out.shapes, _ = d.shapes()
	got := d.floating(anchor{id: 7, right: 2000, bottom: 1000})
	for _, want := range []string{
		`<wpg:wgp>`,
		`<a:xfrm flipV="1"><a:off x="635000" y="317500"/><a:ext cx="635000" cy="317500"/></a:xfrm><a:prstGeom prst="straightConnector1">`,
		`<a:ln w="19050"><a:solidFill><a:srgbClr val="000000"/></a:solidFill><a:tailEnd type="stealth"/></a:ln>`,
		`<a:cubicBezTo>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}

// Two paragraphs of one style with "no space between them" keep their space to
// others; a level of a list sets the indent; columns may differ in width.
func TestSpacingListsColumns(t *testing.T) {
	d := &doc{text: []rune{'a', 13, 'b', 13, 'c', 13}, runs: []run{{}}, uses: []listUse{{id: 5}}, lists: map[int][]level{5: {{}}}}
	for i, style := range []int{1, 2, 2} {
		d.paras = append(d.paras, paraRun{i * 2, para{style: style, before: 120, after: 60, tight: true}})
	}
	got := d.blocks(0, 6)
	var spaces []string
	for _, part := range strings.Split(got, "<w:spacing ")[1:] {
		spaces = append(spaces, part[:strings.Index(part, " w:line=")])
	}
	if want := `w:before="120" w:after="60"|w:before="120" w:after="0"|w:before="0" w:after="60"`; strings.Join(spaces, "|") != want {
		t.Error(spaces)
	}
	if p := (para{left: 720, first: -360}).apply(d, []byte{0x0B, 0x46, 1, 0}); p.left != 0 || p.first != 0 || p.list != 1 {
		t.Errorf("%+v", p)
	}
	cols := d.section([]byte{0x0B, 0x50, 1, 0, 0x03, 0xF2, 0, 0xB8, 0x0B, 0x04, 0xF2, 0, 0x64, 0, 0x03, 0xF2, 1, 0x70, 0x17}, func(string, string, int) string { return "" })
	if !strings.Contains(cols, `<w:col w:w="3000" w:space="100"/><w:col w:w="6000" w:space="0"/>`) {
		t.Error(cols)
	}
}

// A page number stands apart from its paragraph's place, at the right.
func TestFramedParagraph(t *testing.T) {
	d := &doc{}
	list := []byte{0x1B, 0x26, 0x20, 0x18, 0x84, 0xF8, 0xFF} // text, and x = right
	got := para{}.apply(d, list).xml(d, "")
	if want := `<w:framePr w:wrap="around" w:vAnchor="text" w:hAnchor="text" w:xAlign="right"`; !strings.Contains(got, want) {
		t.Errorf("no %s in %s", want, got)
	}
	if got := (para{}).xml(d, ""); strings.Contains(got, "framePr") {
		t.Error(got)
	}
}

// Automatic spacing is named, or list items stand a blank line apart.
func TestAutoSpacing(t *testing.T) {
	got := para{autoBefore: true, autoAfter: true}.xml(&doc{}, "")
	if !strings.Contains(got, `w:beforeAutospacing="1" w:afterAutospacing="1"`) {
		t.Error(got)
	}
}

// Word writes 0xFFFF here in some files; a paragraph cannot be that far apart
// (31680 twips is the most it allows).
func TestSpacingOutOfRange(t *testing.T) {
	p := para{}.apply(&doc{}, []byte{0x13, 0xA4, 0xFF, 0xFF, 0x14, 0xA4, 0xFF, 0xFF})
	if p.before != 0 || p.after != 0 {
		t.Errorf("before %d after %d", p.before, p.after)
	}
}
