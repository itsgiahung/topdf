package odppptx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// broken says that a file gives one of the errors of the package, and never a
// crash.
func broken(t *testing.T, data []byte) error {
	t.Helper()
	start := time.Now()
	out, err := ToPptx(data)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the file took %v", took)
	}
	if err == nil && len(out) == 0 {
		t.Fatal("no result and no error")
	}
	if err != nil && !errors.Is(err, ooxml.ErrBroken) && !errors.Is(err, ooxml.ErrTooBig) &&
		!errors.Is(err, ErrPassword) {
		t.Fatalf("unexpected error %v", err)
	}
	return err
}

func TestPassword(t *testing.T) {
	f := newFile().page("", "")
	f.more = parts{"META-INF/manifest.xml": `<manifest:manifest` +
		` xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0">` +
		`<manifest:file-entry manifest:full-path="/"><manifest:encryption-data/>` +
		`</manifest:file-entry></manifest:manifest>`}
	if err := broken(t, f.zip(t)); !errors.Is(err, ErrPassword) {
		t.Fatalf("got %v, want ErrPassword", err)
	}
}

func TestBrokenParts(t *testing.T) {
	for _, p := range []parts{
		{},
		{"content.xml": ""},
		{"content.xml": "<office:document-content"},
		{"content.xml": `<?xml version="1.0"?><office:document-content` + nsDecl + `/>`},
		{"content.xml": `<?xml version="1.0"?><x:y` + nsDecl + `/>`},
	} {
		if err := broken(t, zipParts(t, p)); err == nil {
			t.Fatalf("%v was accepted", p)
		}
	}
	if err := broken(t, []byte("not a zip")); !errors.Is(err, ooxml.ErrBroken) {
		t.Fatalf("got %v, want ErrBroken", err)
	}
}

func TestCutFiles(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:rect draw:style-name="G" svg:width="1cm" svg:height="1cm"/>`)
	data := f.zip(t)
	for n := 0; n <= len(data); n++ {
		broken(t, data[:n])
	}
}

func TestCorruptedFiles(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", frame(` draw:style-name="G"`, `<text:p>Words</text:p>`))
	source := f.zip(t)
	whole := unpack(t, source)
	rnd := rand.New(rand.NewSource(1))
	for i := 0; i < 300; i++ {
		copied := parts{}
		for name, text := range whole {
			copied[name] = text
		}
		name := "content.xml"
		if i%2 == 1 {
			name = "styles.xml"
		}
		text := []byte(copied[name])
		if len(text) == 0 {
			continue
		}
		for k := 0; k < 1+rnd.Intn(4); k++ {
			at := rnd.Intn(len(text))
			text[at] = byte(rnd.Intn(256))
		}
		copied[name] = string(text)
		broken(t, zipParts(t, copied))
	}
}

// unpack gives the parts of an .odp as text.
func unpack(t *testing.T, data []byte) parts {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := parts{}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(text)
	}
	return out
}

// tooBig says that a file made to blow up is refused as too big.
func tooBig(t *testing.T, f *file) {
	t.Helper()
	if err := broken(t, f.zip(t)); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("got %v, want ErrTooBig", err)
	}
}

func TestTooManyPages(t *testing.T) {
	f := newFile()
	for i := 0; i <= maxPages; i++ {
		f.page("", "")
	}
	tooBig(t, f)
}

func TestTooManyElements(t *testing.T) {
	f := newFile()
	var b strings.Builder
	for i := 0; i <= maxNodes; i++ {
		b.WriteString(`<draw:g/>`)
	}
	tooBig(t, f.page("", b.String()))
}

func TestTooDeep(t *testing.T) {
	f := newFile()
	depth := maxDepth + 2
	f.page("", strings.Repeat(`<draw:g>`, depth)+strings.Repeat(`</draw:g>`, depth))
	tooBig(t, f)
}

func TestTooMuchWork(t *testing.T) {
	f := newFile()
	var b strings.Builder
	for i := 0; i <= maxWork; i++ {
		b.WriteString(`<draw:page-thumbnail/>`)
	}
	tooBig(t, f.page("", b.String()))
}

func TestTableRowsBound(t *testing.T) {
	f := newFile().page("", `<draw:frame svg:width="4in" svg:height="4in">`+
		`<table:table table:name="T"><table:table-row table:number-rows-repeated="100000">`+
		`<table:table-cell><text:p>a</text:p></table:table-cell>`+
		`</table:table-row></table:table></draw:frame>`)
	s := convert(t, f.zip(t)).slide(1)
	if got := strings.Count(s, `<a:tr `); got != maxRows {
		t.Fatalf("got %d rows, want %d", got, maxRows)
	}
}

func TestTableColumnsBound(t *testing.T) {
	f := newFile().page("", `<draw:frame svg:width="4in" svg:height="4in">`+
		`<table:table table:name="T"><table:table-column table:number-columns-repeated="100000"/>`+
		`<table:table-row><table:table-cell><text:p>a</text:p></table:table-cell>`+
		`</table:table-row></table:table></draw:frame>`)
	s := convert(t, f.zip(t)).slide(1)
	if got := strings.Count(s, `<a:gridCol `); got != maxCols {
		t.Fatalf("got %d columns, want %d", got, maxCols)
	}
}

func TestTableCellsBound(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<draw:frame svg:width="4in" svg:height="4in"><table:table table:name="T">`)
	for r := 0; r < 100; r++ {
		b.WriteString(`<table:table-row>`)
		for c := 0; c < 50; c++ {
			b.WriteString(`<table:table-cell><text:p>a</text:p></table:table-cell>`)
		}
		b.WriteString(`</table:table-row>`)
	}
	b.WriteString(`</table:table></draw:frame>`)
	tooBig(t, newFile().page("", b.String()))
}

// A long attribute is dropped before it is read, so an outline of the file can
// never hold more points than the bound of the builder allows.
func TestOutlinePointsBound(t *testing.T) {
	var b strings.Builder
	b.WriteString("M0 0")
	for i := 0; i < maxPoints+100; i++ {
		b.WriteString("L1 1")
	}
	pl := place{x: 0, y: 0, w: 1 << 24, h: 1 << 24, ow: 1 << 24, oh: 1 << 24, m: noAff}
	geom := svgGeom(b.String(), "0 0 1000 1000", pl)
	if got := strings.Count(geom, "<a:lnTo>"); got > maxPoints {
		t.Fatalf("the outline holds %d points", got)
	}
	if geom == "" {
		t.Fatal("the outline is empty")
	}
}

func TestLongAttributeIsDropped(t *testing.T) {
	f := newFile()
	f.autoC = solid("G", "#000000")
	f.page("", `<draw:path draw:style-name="G" svg:width="1in" svg:height="1in"`+
		` svg:viewBox="0 0 10 10" svg:d="`+strings.Repeat("M1 1L2 2", 1000)+`"/>`)
	s := convert(t, f.zip(t)).slide(1)
	want(t, s, `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`)
}
