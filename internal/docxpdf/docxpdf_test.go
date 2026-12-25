package docxpdf

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// smallDocx builds a minimal .docx with the given body text, using the ooxml
// writer.
func smallDocx(t *testing.T, paragraphs ...string) []byte {
	t.Helper()
	var d ooxml.Docx
	for _, text := range paragraphs {
		d.Body.WriteString(`<w:p><w:r><w:t xml:space="preserve">`)
		d.Body.WriteString(ooxml.Escape(text))
		d.Body.WriteString(`</w:t></w:r></w:p>`)
	}
	data, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// countPages counts the pages of a PDF. The page objects sit inside
// compressed object streams, so every FlateDecode stream is unpacked and
// searched for "/Type /Page" (not "/Type /Pages", the tree node).
func countPages(pdf []byte) int {
	count := 0
	// First look in the raw bytes (some writers leave page objects uncompressed).
	count += countPageMarkers(pdf)
	// Then look inside every stream that zlib decompresses.
	for at := 0; ; {
		i := bytes.Index(pdf[at:], []byte("stream"))
		if i < 0 {
			break
		}
		start := at + i + 6
		if start < len(pdf) && pdf[start] == '\r' {
			start++
		}
		if start < len(pdf) && pdf[start] == '\n' {
			start++
		}
		end := bytes.Index(pdf[start:], []byte("endstream"))
		if end < 0 {
			break
		}
		data := bytes.TrimRight(pdf[start:start+end], "\r\n")
		if z, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
			if dec, err := io.ReadAll(z); err == nil {
				count += countPageMarkers(dec)
			}
			z.Close()
		}
		at = start + end + 9
	}
	return count
}

// countPageMarkers counts "/Type /Page" but not "/Type /Pages" in data.
func countPageMarkers(data []byte) int {
	count := 0
	const marker = "/Type /Page" // 11 bytes
	for at := 0; ; {
		i := bytes.Index(data[at:], []byte(marker))
		if i < 0 {
			break
		}
		at += i + len(marker)
		// "/Type /Pages" has an 's' right after "/Page".
		if at < len(data) && data[at] == 's' {
			continue
		}
		count++
	}
	return count
}

func TestConvert(t *testing.T) {
	docx := smallDocx(t, "Hello, world.")
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("does not start with %%PDF-: %.20s", pdf)
	}
	if pages := countPages(pdf); pages != 1 {
		t.Errorf("got %d pages, want 1", pages)
	}
}

func TestMultiplePages(t *testing.T) {
	// Enough paragraphs to spill onto a second page.
	var paragraphs []string
	for range 100 {
		paragraphs = append(paragraphs, "A line of text that takes up some room on the page.")
	}
	docx := smallDocx(t, paragraphs...)
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("does not start with %%PDF-")
	}
	if pages := countPages(pdf); pages < 2 {
		t.Errorf("got %d pages, want at least 2", pages)
	}
}

func TestVietnamese(t *testing.T) {
	docx := smallDocx(t, "Nguyễn Thị Ngọc Ánh", "Tiếng Việt có dấu")
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("does not start with %%PDF-")
	}
	if pages := countPages(pdf); pages != 1 {
		t.Errorf("got %d pages, want 1", pages)
	}
}

func TestGarbage(t *testing.T) {
	// Garbage gives an error, not a panic.
	if _, err := Convert(context.Background(), []byte("not a docx")); err == nil {
		t.Error("no error for garbage")
	}
	if _, err := Convert(context.Background(), nil); err == nil {
		t.Error("no error for nil")
	}
	// A zip that is not a .docx.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("hello.txt")
	w.Write([]byte("hello"))
	z.Close()
	if _, err := Convert(context.Background(), buf.Bytes()); err == nil {
		t.Error("no error for a non-docx zip")
	}
	// The next conversion still works.
	docx := smallDocx(t, "Still here.")
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("next conversion failed")
	}
}

func TestCancel(t *testing.T) {
	docx := smallDocx(t, "Hello.")
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before the call
	start := time.Now()
	_, _ = Convert(ctx, docx)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v after cancel", took)
	}
}

func TestConcurrent(t *testing.T) {
	docx := smallDocx(t, "Concurrent conversion.")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pdf, err := Convert(context.Background(), docx)
			if err == nil && !bytes.HasPrefix(pdf, []byte("%PDF-")) {
				err = errNotPDF
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("conversion %d: %v", i, err)
		}
	}
}

var errNotPDF = &notPDFError{}

type notPDFError struct{}

func (e *notPDFError) Error() string { return "not a PDF" }

func TestEmptyDocx(t *testing.T) {
	// A .docx with no paragraphs still gives a PDF.
	docx := smallDocx(t)
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("does not start with %%PDF-")
	}
	if pages := countPages(pdf); pages != 1 {
		t.Errorf("got %d pages, want 1", pages)
	}
}

func TestGarbageZip(t *testing.T) {
	// A zip with a word/document.xml that is not valid XML.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("word/document.xml")
	w.Write([]byte("<<<not xml>>>"))
	w2, _ := z.Create("[Content_Types].xml")
	w2.Write([]byte(`<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`))
	z.Close()
	// Must not panic; error or success are both fine.
	_, _ = Convert(context.Background(), buf.Bytes())
	// And the next conversion still works.
	docx := smallDocx(t, "After garbage zip.")
	pdf, err := Convert(context.Background(), docx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Error("next conversion failed")
	}
}

// Files made to stall the engine or to stop it, all found by damaging good ones.
func TestHostile(t *testing.T) {
	in := func(body string) []byte {
		var d ooxml.Docx
		d.Body.WriteString(body)
		data, err := d.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	cell := func(borders, text string) string {
		return `<w:tbl><w:tblPr><w:tblLayout w:type="fixed"/>` + borders + `</w:tblPr><w:tblGrid><w:gridCol w:w="1000"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="1000" w:type="dxa"/></w:tcPr><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:p/>`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for name, body := range map[string]string{
		"a word without end":  cell("", strings.Repeat("A", 100_000)),
		"a border below zero": cell(`<w:tblBorders><w:top w:val="single" w:sz="-1"/><w:left w:val="single" w:sz="NaN"/></w:tblBorders>`, "x"),
	} {
		if pdf, err := Convert(ctx, in(body)); err != nil || countPages(pdf) == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Convert(ctx, in("<w:p>"+strings.Repeat("<w:r>", 100_000)+strings.Repeat("</w:r>", 100_000)+"</w:p>")); err == nil || ctx.Err() != nil {
		t.Errorf("runs in runs: %v", err)
	}
}

// Forms leave room to write as underlined spaces between plain ones.
func TestUnderlinedSpaces(t *testing.T) {
	pdf := func(middle, after string) []byte {
		var d ooxml.Docx
		d.Body.WriteString(`<w:p><w:r><w:t xml:space="preserve">Ngày </w:t></w:r><w:r><w:rPr>` + middle + `</w:rPr><w:t xml:space="preserve">        </w:t></w:r><w:r>` + after + `<w:t xml:space="preserve"> tháng</w:t></w:r></w:p>`)
		data, err := d.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		if data, err = Convert(context.Background(), data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	for name, after := range map[string]string{"word": "", "tab": "<w:tab/>"} {
		if bytes.Equal(pdf(`<w:u w:val="single"/>`, after), pdf("", after)) {
			t.Errorf("no line under the spaces before a %s", name)
		}
	}
}

// drawn gives what the pages of a body of w: elements draw, and the letters of
// their fonts, unpacked.
func drawn(t *testing.T, body string) string {
	t.Helper()
	return drawnDocx(t, &ooxml.Docx{}, body)
}

func drawnDocx(t *testing.T, d *ooxml.Docx, body string) string {
	t.Helper()
	return streams(t, d, body, "BT\n", "beginbf")
}

func drawnDocxAll(t *testing.T, d *ooxml.Docx, body string) string {
	t.Helper()
	return streams(t, d, body, " m\n")
}

// streams gives the parts of the PDF that hold one of the marks.
func streams(t *testing.T, d *ooxml.Docx, body string, marks ...string) string {
	t.Helper()
	d.Body.WriteString(body)
	data, err := d.Bytes(nil)
	if err == nil {
		data, err = Convert(context.Background(), data)
	}
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, part := range bytes.Split(data, []byte("stream\n"))[1:] {
		text, _, _ := bytes.Cut(part, []byte("endstream"))
		if z, err := zlib.NewReader(bytes.NewReader(part)); err == nil {
			text, _ = io.ReadAll(z)
		}
		if slices.ContainsFunc(marks, func(m string) bool { return bytes.Contains(text, []byte(m)) }) {
			out.Write(text)
		}
	}
	return out.String()
}

func TestCells(t *testing.T) {
	table := func(row, cell, text string) string {
		return `<w:tbl><w:tblPr><w:tblW w:w="0" w:type="auto"/></w:tblPr><w:tblGrid><w:gridCol w:w="1500"/></w:tblGrid><w:tr><w:trPr>` + row +
			`</w:trPr><w:tc><w:tcPr><w:tcW w:w="1500" w:type="dxa"/>` + cell + `</w:tcPr><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:p/>`
	}
	const long = "một câu dài hơn hẳn bề ngang của ô này"
	const exact = `<w:trHeight w:val="300" w:hRule="exact"/>`
	for name, c := range map[string]struct{ with, without, op string }{
		"exact height cuts":  {table(exact, "", long), table(exact, "", "một"), " 75 15 re\nW\n"},
		"tbRl turns letters": {table("", `<w:textDirection w:val="tbRl"/>`, "chữ"), table("", `<w:textDirection w:val="tbRl"/>`, "漢字"), "0 -1 1 0 "},
		"tcFitText squeezes": {table("", `<w:tcFitText/>`, "một câu khá là dài đó"), table("", `<w:tcFitText/>`, long), " Tz"},
	} {
		if !strings.Contains(drawn(t, c.with), c.op) || strings.Contains(drawn(t, c.without), c.op) {
			t.Errorf("%s: %q is not where it should be", name, c.op)
		}
	}
}

func TestLongEndnotes(t *testing.T) {
	lines := strings.Repeat(`<w:p><w:r><w:t>line</w:t></w:r></w:p>`, 120)
	pages := func(body, note string) int {
		var d ooxml.Docx
		d.Body.WriteString(body)
		d.Endnotes.WriteString(note)
		data, err := d.Bytes(nil)
		if err == nil {
			data, err = Convert(context.Background(), data)
		}
		if err != nil {
			t.Fatal(err)
		}
		return countPages(data)
	}
	want := pages(lines, "")
	if n := pages(`<w:p><w:r><w:endnoteReference w:id="1"/></w:r></w:p>`, `<w:endnote w:id="1">`+lines+`</w:endnote>`); want < 2 || n != want {
		t.Errorf("120 lines take %d pages in an endnote, %d in the text", n, want)
	}
}

// hMerge is the older way to say gridSpan.
func TestMergedAcross(t *testing.T) {
	table := func(cells string) string {
		return `<w:tbl><w:tblGrid><w:gridCol w:w="500"/><w:gridCol w:w="3000"/><w:gridCol w:w="900"/></w:tblGrid><w:tr>` + cells + `</w:tr></w:tbl><w:p/>`
	}
	cell := func(merge, text string) string {
		return `<w:tc><w:tcPr>` + merge + `</w:tcPr><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:tc>`
	}
	const long = "một câu dài hơn cột đầu"
	old := drawn(t, table(cell(`<w:tcW w:w="500" w:type="dxa"/><w:hMerge w:val="restart"/>`, long)+cell(`<w:tcW w:w="3000" w:type="dxa"/><w:hMerge/>`, "")+cell(`<w:tcW w:w="900" w:type="dxa"/>`, "cuối")))
	if want := drawn(t, table(cell(`<w:tcW w:w="3500" w:type="dxa"/><w:gridSpan w:val="2"/>`, long)+cell(`<w:tcW w:w="900" w:type="dxa"/>`, "cuối"))); old != want {
		t.Errorf("hMerge draws\n%s\ngridSpan draws\n%s", old, want)
	}
}

// A row that holds only hidden paragraphs is left out, and with it its lines.
func TestHiddenRow(t *testing.T) {
	const hidden = `<w:rPr><w:vanish/></w:rPr>`
	table := `<w:tbl><w:tblPr><w:tblBorders><w:top w:val="single" w:sz="4"/><w:bottom w:val="single" w:sz="4"/></w:tblBorders></w:tblPr><w:tblGrid><w:gridCol w:w="1500"/></w:tblGrid><w:tr><w:tc><w:p><w:pPr>` +
		hidden + `</w:pPr><w:r>` + hidden + `<w:t>ẩn</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`
	const text = `<w:p><w:r><w:t>hiện</w:t></w:r></w:p>`
	if got, want := drawn(t, table+text), drawn(t, text); got != want {
		t.Errorf("draws\n%s\nwithout the table\n%s", got, want)
	}
}

// wmf makes a picture of MathType: it goes on writing where it stands.
func wmf(records ...[]byte) []byte {
	le := binary.LittleEndian
	head := []byte{1, 0, 9, 0, 0, 3, 0, 0, 0, 0, 4, 0, 100, 0, 0, 0, 0, 0}
	out := append([]byte{0xD7, 0xCD, 0xC6, 0x9A, 0, 0, 0, 0, 0, 0, 0xE8, 3, 0xE8, 3, 0xE8, 3, 0, 0, 0, 0, 0, 0}, head...)
	records = append([][]byte{wmfRecord(0x20B, 0, 0), wmfRecord(0x20C, 1000, 1000), wmfRecord(0x12E, 25)}, append(records, wmfRecord(0))...)
	for _, r := range records {
		out = append(out, r...)
	}
	sum := uint16(0)
	for i := 0; i < 20; i += 2 {
		sum ^= le.Uint16(out[i:])
	}
	le.PutUint16(out[20:], sum)
	return out
}

func wmfRecord(kind uint16, words ...uint16) []byte {
	le := binary.LittleEndian
	out := le.AppendUint16(le.AppendUint32(nil, uint32(3+len(words))), kind)
	for _, w := range words {
		out = le.AppendUint16(out, w)
	}
	return out
}

func wmfFont(name string) []byte {
	words := []uint16{0xFF38, 0, 0, 0, 400, 0, 0x200, 0, 0} // 200 high, characters of a sign font
	for b := append([]byte(name), 0, 0); len(b) >= 2; b = b[2:] {
		words = append(words, uint16(b[0])|uint16(b[1])<<8)
	}
	return wmfRecord(0x2FB, words...)
}

// The letters of a formula stand where the pen is, not in the corner, and signs
// of Symbol do not come out as letters.
func TestFormulaPicture(t *testing.T) {
	letter := func(c byte) []byte { return wmfRecord(0xA32, 0, 0, 1, 0, uint16(c)) }
	draw := func(records ...[]byte) string {
		var d ooxml.Docx
		id := d.Picture("", wmf(records...))
		if id == "" {
			t.Fatal("not taken for a picture")
		}
		return drawnDocx(t, &d, `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="1270000" cy="1270000"/><wp:docPr id="1" name=""/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="0" name=""/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="`+
			id+`"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="1270000" cy="1270000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`)
	}
	moved := func(font string, c byte) string {
		return draw(wmfFont(font), wmfRecord(0x12D, 0), wmfRecord(0x214, 500, 300), letter(c))
	}
	here := draw(wmfFont("Times New Roman"), wmfRecord(0x12D, 0), wmfRecord(0x214, 500, 600), letter('x'))
	if there := moved("Times New Roman", 'x'); there == here || !strings.Contains(there, "0.2952756 ") {
		t.Errorf("a letter does not follow the pen:\n%s", there)
	}
	// Twice as high and asked to be as wide as before: a tall narrow bracket.
	tall := wmfFont("Symbol")
	tall[6], tall[7], tall[8] = 0x70, 0xFE, 118 // 400 high, 118 wide on average
	if got := draw(tall, wmfRecord(0x12D, 0), wmfRecord(0x214, 500, 300), letter(')')); !strings.Contains(got, "0.1965") && !strings.Contains(got, "0.1966") {
		t.Errorf("a bracket is not kept narrow:\n%s", got[strings.LastIndex(got, "BT"):])
	}
	for sign, got := range map[string]string{"<2208>": moved("Symbol", 0xCE), "<211D>": moved("Euclid Extra", 0xA1)} {
		if !strings.Contains(strings.ToUpper(got), sign) {
			t.Errorf("no sign %s in\n%s", sign, got)
		}
	}
}

// Text with a tab keeps clear of a picture on its right on every line, also of
// one that starts a little below the top of the paragraph.
func TestTabBesidePicture(t *testing.T) {
	baselines := func(offset string) int {
		var d ooxml.Docx
		id := d.Picture("", wmf(wmfRecord(0x214, 0, 0), wmfRecord(0x213, 1000, 1000)))
		page := drawnDocx(t, &d, `<w:p><w:r><w:drawing><wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="1" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="margin"><wp:align>right</wp:align></wp:positionH><wp:positionV relativeFrom="paragraph"><wp:posOffset>`+offset+
			`</wp:posOffset></wp:positionV><wp:extent cx="2700000" cy="2700000"/><wp:wrapSquare wrapText="bothSides"/><wp:docPr id="1" name=""/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="0" name=""/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="`+
			id+`"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="2700000" cy="2700000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r><w:r><w:t>1.</w:t></w:r><w:r><w:tab/></w:r><w:r><w:t>`+
			strings.Repeat("một câu dài ", 40)+`</w:t></w:r></w:p>`)
		lines := map[string]bool{}
		for _, m := range regexp.MustCompile(` ([\d.]+) T[dm]\n`).FindAllStringSubmatch(page, -1) {
			lines[m[1]] = true
		}
		return len(lines)
	}
	if low, top := baselines("31750"), baselines("0"); low != top || top < 5 {
		t.Errorf("%d lines beside a picture a little lower, %d beside one at the top", low, top)
	}
}

// A drawing of a hidden run is hidden, whether it floats or stands in the line.
func TestHiddenDrawing(t *testing.T) {
	const shape = `<a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr/><wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="900000" cy="900000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></wps:spPr><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic>`
	page := func(look string) string {
		return drawn(t, `<w:p><w:r><w:t>chữ</w:t></w:r><w:r>`+look+`<w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="1" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="margin"><wp:posOffset>0</wp:posOffset></wp:positionH><wp:positionV relativeFrom="margin"><wp:posOffset>0</wp:posOffset></wp:positionV><wp:extent cx="900000" cy="900000"/><wp:wrapNone/><wp:docPr id="1" name=""/>`+shape+`</wp:anchor></w:drawing></w:r></w:p>`)
	}
	if plain := drawn(t, `<w:p><w:r><w:t>chữ</w:t></w:r></w:p>`); page(`<w:rPr><w:vanish/></w:rPr>`) != plain || page("") == plain {
		t.Error("a hidden drawing shows, or one that is not hidden does not")
	}
}

// A page break between paragraphs, which some programs write, is one all the
// same, as in Word.
func TestBreakBetweenParagraphs(t *testing.T) {
	var d ooxml.Docx
	d.Body.WriteString(`<w:p><w:r><w:t>one</w:t></w:r></w:p><w:br w:type="page"/><w:p><w:r><w:t>two</w:t></w:r></w:p>`)
	data, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := Convert(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if n := countPages(pdf); n != 2 {
		t.Errorf("%d pages, not 2", n)
	}
}

// Clip art counts upwards from the foot: a negative height of the window.
func TestPictureUpsideDown(t *testing.T) {
	var d ooxml.Docx
	data := wmf(wmfRecord(0x20B, 1000, 0), wmfRecord(0x20C, 0xFC18, 1000), wmfRecord(0x2FC, 0, 0x00FF, 0, 0), wmfRecord(0x12D, 0),
		wmfRecord(0x324, 3, 0, 0, 500, 0, 0, 500))
	id := d.Picture("", data)
	got := drawnDocxAll(t, &d, `<w:p><w:r><w:drawing><wp:inline><wp:extent cx="1270000" cy="1270000"/><wp:docPr id="1" name=""/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="0" name=""/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="`+
		id+`"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="1270000" cy="1270000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`)
	if !strings.Contains(got, "0 0.015748031 m\n0.492126 0.015748031 l\n0 0.507874 l") {
		t.Errorf("the triangle does not stand in the lower left corner:\n%s", got)
	}
}

// Only a font whose letters are of unknown width is reported, once.
func TestReport(t *testing.T) {
	var d ooxml.Docx
	for _, font := range []string{"Arial", "Verdana", "No Such Font", "no such font"} {
		for _, look := range []string{"", "<w:b/>"} {
			d.Body.WriteString(`<w:p><w:r><w:rPr><w:rFonts w:ascii="` + font + `" w:hAnsi="` + font + `"/>` + look + `</w:rPr><w:t>text</w:t></w:r></w:p>`)
		}
	}
	docx, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	if _, err := Report(context.Background(), func(font string) { missing = append(missing, font) }, docx, docx); err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || !strings.EqualFold(missing[0], "No Such Font") {
		t.Errorf("missing: %q", missing)
	}
}

// A text box in the line stands after the words before it, not on them.
func TestBoxAmongWords(t *testing.T) {
	left := func(words string) string {
		page := drawn(t, `<w:p><w:r><w:t xml:space="preserve">`+words+`</w:t></w:r><w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="900000" cy="450000"/><wp:docPr id="1" name=""/><a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr txBox="1"/><wps:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="900000" cy="450000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></wps:spPr><wps:txbx><w:txbxContent><w:p><w:r><w:t>box</w:t></w:r></w:p></w:txbxContent></wps:txbx><wps:bodyPr/></wps:wsp></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`)
		m := regexp.MustCompile(`1 0 0 rg\s+([\d.]+) `).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no red box in\n%s", page)
		}
		return m[1]
	}
	if none, some := left(""), left("words before it "); none == some {
		t.Errorf("the box starts at %s with and without words before it", some)
	}
}
