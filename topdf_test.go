package topdf

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/docxpdf"
)

func zipped(parts ...string) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for i := 0; i < len(parts); i += 2 {
		w, _ := z.Create(parts[i])
		_, _ = w.Write([]byte(parts[i+1]))
	}
	_ = z.Close()
	return out.Bytes()
}

// Every kind is found from its content alone.
func TestKinds(t *testing.T) {
	office := `xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0"`
	open := func(kind, body string) []byte {
		return zipped("mimetype", "application/vnd.oasis.opendocument."+kind,
			"content.xml", `<office:document-content `+office+`><office:body>`+body+`</office:body></office:document-content>`)
	}
	files := map[string][]byte{
		"rtf": []byte(`{\rtf1 xin ch\u224?o}`),
		"odt": open("text", `<office:text><text:p>xin chào</text:p></office:text>`),
		"ods": open("spreadsheet", `<office:spreadsheet><table:table table:name="A"><table:table-row><table:table-cell office:value-type="string"><text:p>xin</text:p></table:table-cell></table:table-row></table:table></office:spreadsheet>`),
		"odp": open("presentation", `<office:presentation><draw:page draw:name="1"/></office:presentation>`),
	}
	for _, name := range []string{"don-xin-phep.doc", "don-xin-phep.docx", "bang-diem.xlsx", "thuyet-trinh.pptx"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = data
	}
	for name, file := range files {
		if pdf, err := Convert(context.Background(), file); err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			t.Errorf("%s: %v, %.10q", name, err, pdf)
		}
	}
}

// A template that only names an old font is not taken for old text.
func TestOldVietnamese(t *testing.T) {
	for text, want := range map[string]bool{`Tr\'ad\'eang h\'e4c`: true, `Tr\u432?\u7901?ng h\u7885?c`: false, "abc": false} {
		file := []byte(`{\rtf1\ansi{\fonttbl{\f0 .VnTime;}}\f0 ` + text + `}`)
		if got := OldVietnamese(context.Background(), file); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	if OldVietnamese(context.Background(), []byte(`{\rtf1\ansi{\fonttbl{\f0 Arial;}}\f0 caf\'e9}`)) {
		t.Error("French taken for old Vietnamese")
	}
}

func TestRefused(t *testing.T) {
	for name, file := range map[string][]byte{
		"nothing": nil, "text": []byte("just text"), "a PDF": []byte("%PDF-1.4"), "another zip": zipped("a.txt", "a"),
	} {
		if _, err := Convert(context.Background(), file); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, file := range map[string][]byte{
		"cut short": []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), "empty document": zipped("[Content_Types].xml", "", "word/document.xml", "<"),
	} {
		if _, err := Convert(context.Background(), file); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Convert(ctx, []byte(`{\rtf1 a}`)); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// Two documents that make one PDF keep their pages, texts and order.
func TestParts(t *testing.T) {
	var docs [][]byte
	for _, text := range []string{`one(1 0 R)\page two`, `three`} {
		docx, err := toDocx(context.Background(), []byte(`{\rtf1 `+text+`}`), Options{})
		if err != nil {
			t.Fatal(err)
		}
		docs = append(docs, docx...)
	}
	pdf, err := docxpdf.Convert(context.Background(), docs...)
	if err != nil || !bytes.Contains(pdf, []byte("/Type /Pages /Count 3 ")) {
		t.Fatalf("%v, %d bytes", err, len(pdf))
	}
	table := pdf[bytes.LastIndex(pdf, []byte("\nxref\n"))+1:]
	for n, row := range bytes.Split(table, []byte("\n"))[3:] {
		if bytes.HasPrefix(row, []byte("trailer")) {
			break
		}
		offset, _ := strconv.Atoi(string(row[:10]))
		if want := fmt.Sprintf("%d 0 obj\n", n+1); !bytes.HasPrefix(pdf[offset:], []byte(want)) {
			t.Fatalf("object %d is not at %d", n+1, offset)
		}
	}
}

func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	file := []byte(`{\rtf1 ` + strings.Repeat(`a few words\par `, 20000) + `}`) // takes about a second
	if _, err := Convert(ctx, file); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

// A web page packed into a .docx once came out as an empty sheet.
func TestWebPage(t *testing.T) {
	page := func(text string) []byte {
		return zipped("[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`, "word/document.xml", `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body><w:altChunk r:id="c"/></w:body></w:document>`,
			"word/_rels/document.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="c" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/aFChunk" Target="/word/a.mht"/></Relationships>`,
			"word/a.mht", "MIME-Version: 1.0\nContent-Type: multipart/related;\n  boundary=\"b\"\n\n--b\nContent-Type: text/html\n\n<!DOCTYPE html><p>"+text+"\n--b--")
	}
	empty, err := Convert(t.Context(), page(""))
	if err != nil {
		t.Fatal(err)
	}
	full, err := Convert(t.Context(), page("Cộng hòa xã hội chủ nghĩa Việt Nam"))
	if err != nil || len(full) < len(empty)+1000 { // the letters of the font
		t.Errorf("%d bytes, empty %d: %v", len(full), len(empty), err)
	}
}

// The files shown in the README.
func TestSamples(t *testing.T) {
	files, _ := filepath.Glob("docs/samples/*.*")
	n := 0
	for _, name := range files {
		if ext := filepath.Ext(name); ext == ".png" || ext == ".gif" || ext == ".py" {
			continue
		}
		n++
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if pdf, err := Convert(t.Context(), data); err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n != 3 {
		t.Errorf("%d samples, want 3", n)
	}
}
