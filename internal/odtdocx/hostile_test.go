package odtdocx

import (
	"archive/zip"
	"bytes"
	"errors"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// rich is a file that uses a little of everything, so that cutting and
// corrupting it reaches most of the code.
func rich(t *testing.T) []byte {
	t.Helper()
	styles := `<office:document-styles><office:styles>` + defParagraph +
		`<text:list-style style:name="L1"><text:list-level-style-number text:level="1" style:num-suffix="." style:num-format="1">` +
		`<style:list-level-properties><style:list-level-label-alignment fo:margin-left="0.5in" fo:text-indent="-0.25in"/></style:list-level-properties>` +
		`</text:list-level-style-number></text:list-style>` +
		`<style:style style:name="H" style:family="paragraph" style:parent-style-name="Standard">` +
		`<style:text-properties fo:font-weight="bold" fo:color="#123456" style:text-underline-style="solid"/></style:style>` +
		`<style:style style:name="T" style:family="table"><style:table-properties style:width="5in"/></style:style>` +
		`<style:style style:name="T.A" style:family="table-column"><style:table-column-properties style:column-width="2.5in"/></style:style>` +
		`<style:style style:name="T.C" style:family="table-cell"><style:table-cell-properties fo:border="0.5pt solid #000000"/></style:style>` +
		`</office:styles><office:automatic-styles>` +
		`<style:page-layout style:name="Mpm1"><style:page-layout-properties fo:page-width="8.2681in" fo:page-height="11.6929in"` +
		` fo:margin-top="0.3937in" fo:margin-bottom="0.3937in" fo:margin-left="0.9846in" fo:margin-right="0.7874in"/>` +
		`<style:header-style><style:header-footer-properties fo:min-height="0.3937in"/></style:header-style></style:page-layout>` +
		`</office:automatic-styles><office:master-styles>` +
		`<style:master-page style:name="Standard" style:page-layout-name="Mpm1">` +
		`<style:header><text:p>head</text:p></style:header>` +
		`<style:footer><text:p>page <text:page-number>1</text:page-number></text:p></style:footer>` +
		`</style:master-page></office:master-styles></office:document-styles>`
	content := `<office:document-content><office:automatic-styles>` +
		`<style:style style:name="P1" style:family="paragraph"><style:paragraph-properties fo:text-align="justify"` +
		` fo:margin-left="0.2in" fo:line-height="120%"/></style:style>` +
		`<style:style style:name="T1" style:family="text"><style:text-properties fo:font-size="150%" fo:font-style="italic"/></style:style>` +
		`</office:automatic-styles><office:body><office:text>` +
		`<text:h text:outline-level="1"><text:span text:style-name="T1">Title</text:span></text:h>` +
		`<text:p text:style-name="P1">text <text:tab/> more<text:s text:c="2"/>end<text:line-break/>last` +
		`<text:note text:note-class="footnote"><text:note-citation>1</text:note-citation>` +
		`<text:note-body><text:p>note</text:p></text:note-body></text:note></text:p>` +
		`<text:list text:style-name="L1"><text:list-item><text:p>one</text:p></text:list-item>` +
		`<text:list-item><text:p>two</text:p></text:list-item></text:list>` +
		`<table:table table:style-name="T"><table:table-column table:style-name="T.A" table:number-columns-repeated="2"/>` +
		`<table:table-row><table:table-cell table:style-name="T.C"><text:p>a</text:p></table:table-cell>` +
		`<table:table-cell table:style-name="T.C"><text:p>b</text:p></table:table-cell></table:table-row></table:table>` +
		`<text:p><draw:frame text:anchor-type="as-char" svg:width="1in" svg:height="1in">` +
		`<draw:image xlink:href="Pictures/a.png"/></draw:frame></text:p>` +
		`<text:p><draw:custom-shape draw:type="ellipse" text:anchor-type="char" svg:width="1in" svg:height="1in"` +
		` svg:x="1in" svg:y="1in"><text:p>box</text:p></draw:custom-shape></text:p>` +
		`</office:text></office:body></office:document-content>`
	return buildOdt(t, map[string]string{
		"styles.xml":     styles,
		"content.xml":    content,
		"Pictures/a.png": onePixelPNG,
		"meta.xml":       `<office:document-meta/>`,
		"settings.xml":   `<office:document-settings/>`,
	})
}

func TestCutAtManyLengths(t *testing.T) {
	file := rich(t)
	step := max(len(file)/100, 1)
	for n := 0; n <= len(file); n += step {
		start := time.Now()
		_, err := toDocx(file[:n])
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("a file of %d bytes took %v", n, d)
		}
		if err != nil && !errors.Is(err, ooxml.ErrBroken) && !errors.Is(err, ooxml.ErrTooBig) {
			t.Fatalf("a cut file gives %v", err)
		}
	}
}

func TestCorruptParts(t *testing.T) {
	file := rich(t)
	base := unzip(t, file)
	var names []string
	for name := range base {
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		t.Fatal("no parts to corrupt")
	}
	rng := rand.New(rand.NewSource(7))
	junk := []byte(`<>/"'&=;: abcdefgh 漢字 ‮ 0x<>&` + "\x00\x01\xff")
	for i := range 300 {
		parts := make(map[string]string, len(base))
		for name, data := range base {
			parts[name] = data
		}
		name := names[rng.Intn(len(names))]
		data := []byte(parts[name])
		if len(data) == 0 {
			continue
		}
		switch rng.Intn(4) {
		case 0: // a few wrong bytes
			for range 1 + rng.Intn(8) {
				data[rng.Intn(len(data))] = junk[rng.Intn(len(junk))]
			}
		case 1: // cut somewhere
			data = data[:rng.Intn(len(data))]
		case 2: // a piece thrown in
			at := rng.Intn(len(data))
			data = append(data[:at:at], append([]byte(string(junk[rng.Intn(len(junk))])), data[at:]...)...)
		case 3: // a piece taken out
			at := rng.Intn(len(data))
			end := min(at+1+rng.Intn(40), len(data))
			data = append(data[:at:at], data[end:]...)
		}
		parts[name] = string(data)
		broken := repack(t, parts)
		start := time.Now()
		docx, err := toDocx(broken)
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("corruption %d took %v", i, d)
		}
		if err == nil {
			if _, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx))); err != nil {
				t.Fatalf("corruption %d gave a result that is no zip: %v", i, err)
			}
		}
	}
}

// repack writes the parts again as a plain zip.
func repack(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBoundWork(t *testing.T) {
	old := maxWork
	maxWork = 30
	defer func() { maxWork = old }()
	var b strings.Builder
	for range 40 {
		b.WriteString("<text:p>x</text:p>")
	}
	if _, err := toDocx(one(t, "", b.String())); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("want ErrTooBig, got %v", err)
	}
}

func TestBoundNodes(t *testing.T) {
	old := maxNodes
	maxNodes = 40
	defer func() { maxNodes = old }()
	var b strings.Builder
	b.WriteString("<text:p>")
	for range 50 {
		b.WriteString("<text:span>x</text:span>")
	}
	b.WriteString("</text:p>")
	if _, err := toDocx(one(t, "", b.String())); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("want ErrTooBig, got %v", err)
	}
}

func TestBoundDepth(t *testing.T) {
	old := maxDepth
	maxDepth = 8
	defer func() { maxDepth = old }()
	var b strings.Builder
	b.WriteString("<text:p>")
	for range 10 {
		b.WriteString("<text:span>")
	}
	b.WriteString("x")
	for range 10 {
		b.WriteString("</text:span>")
	}
	b.WriteString("</text:p>")
	if _, err := toDocx(one(t, "", b.String())); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("want ErrTooBig, got %v", err)
	}
}

func TestBoundRepeats(t *testing.T) {
	// A file that asks for a billion rows and columns must not make them.
	table := `<table:table><table:table-column table:table-columns-repeated="1000000000" table:number-columns-repeated="1000000000"/>` +
		`<table:table-row table:number-rows-repeated="1000000000">` +
		`<table:table-cell table:number-columns-repeated="1000000000"><text:p>x</text:p></table:table-cell>` +
		`</table:table-row></table:table>`
	start := time.Now()
	docx, err := toDocx(one(t, "", table))
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("a table of a billion cells took %v", d)
	}
	if n := strings.Count(body(t, docx), "<w:tr>"); n > 100 {
		t.Fatalf("%d rows from one repeated row", n)
	}
	if n := strings.Count(body(t, docx), "<w:gridCol"); n > 300 {
		t.Fatalf("%d columns from one repeated column", n)
	}
}

func TestBoundRowsOfATable(t *testing.T) {
	old := maxWork
	maxWork = 200
	defer func() { maxWork = old }()
	var b strings.Builder
	b.WriteString("<table:table>")
	for range 100 {
		b.WriteString(`<table:table-row><table:table-cell><text:p>x</text:p></table:table-cell></table:table-row>`)
	}
	b.WriteString("</table:table>")
	if _, err := toDocx(one(t, "", b.String())); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("want ErrTooBig, got %v", err)
	}
}

func TestUnpackedSizeIsBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("it makes a part of 300 MB")
	}
	// One part of zeros packs into a few hundred kilobytes but would take
	// more than the 256 MB that all parts together may have.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("content.xml")
	if err != nil {
		t.Fatal(err)
	}
	zero := make([]byte, 1<<20)
	for range 300 {
		if _, err := w.Write(zero); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := toDocx(buf.Bytes()); !errors.Is(err, ooxml.ErrTooBig) {
		t.Fatalf("want ErrTooBig, got %v", err)
	}
}

func TestExternalPictureIsNotFetched(t *testing.T) {
	frame := `<text:p><draw:frame text:anchor-type="as-char" svg:width="1in" svg:height="1in">` +
		`<draw:image xlink:href="http://example.com/a.png"/></draw:frame></text:p>`
	docx, err := toDocx(one(t, "", frame))
	if err != nil {
		t.Fatal(err)
	}
	for name := range unzip(t, docx) {
		if strings.Contains(name, "media/") {
			t.Fatalf("the picture of an address of the network is in the file: %s", name)
		}
	}
}

func TestEmptyAndOddFiles(t *testing.T) {
	for _, file := range [][]byte{
		nil,
		{},
		[]byte("not a zip at all"),
		{0x50, 0x4b, 0x03, 0x04},
	} {
		if _, err := toDocx(file); err == nil {
			t.Errorf("%q gave no error", file)
		}
	}
}

func TestNoMainPart(t *testing.T) {
	// A zip with no content.xml is not a text document.
	odt := buildOdt(t, map[string]string{"content.xml": ""})
	if _, err := toDocx(odt); !errors.Is(err, ooxml.ErrBroken) {
		t.Fatalf("want ErrBroken, got %v", err)
	}
}
