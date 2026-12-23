package docxpdf

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"io"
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

// drawn gives what the pages of a body of w: elements draw, unpacked.
func drawn(t *testing.T, body string) string {
	t.Helper()
	var d ooxml.Docx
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
		if z, err := zlib.NewReader(bytes.NewReader(part)); err == nil {
			text, _ := io.ReadAll(z)
			if bytes.Contains(text, []byte("BT\n")) {
				out.Write(text)
			}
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
