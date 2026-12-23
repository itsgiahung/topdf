package odsxlsx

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

// rich makes a workbook that uses many of the parts that the reading walks
// through, so that cutting it anywhere has a good chance of damage.
func rich(t *testing.T) []byte {
	t.Helper()
	auto := `<number:number-style style:name="N1"><number:number number:decimal-places="2" number:grouping="true"/></number:number-style>
		<number:date-style style:name="N2"><number:day/><number:text>/</number:text><number:month/><number:text>/</number:text><number:year/></number:date-style>
		<style:style style:name="co1" style:family="table-column"><style:table-column-properties style:column-width="0.9in"/></style:style>
		<style:style style:name="ro1" style:family="table-row"><style:table-row-properties style:row-height="0.3in"/></style:style>
		<style:style style:name="T1" style:family="text"><style:text-properties fo:font-weight="bold"/></style:style>
		<style:style style:name="ce1" style:family="table-cell" style:data-style-name="N1">
			<style:table-cell-properties fo:background-color="#eeeeee" fo:border="0.5pt solid #000000"/>
			<style:text-properties fo:font-size="11pt"/><style:map style:condition="cell-content()&gt;10" style:apply-style-name="ce2"/>
		</style:style>
		<style:style style:name="ce2" style:family="table-cell"><style:table-cell-properties fo:background-color="#ff0000"/></style:style>
		<style:style style:name="ce3" style:family="table-cell" style:data-style-name="N2"/>
		<style:page-layout style:name="PL"><style:page-layout-properties fo:page-width="8.5in" fo:page-height="11in"/></style:page-layout>
		<style:master-page style:name="PM" style:page-layout-name="PL"><style:header><text:p>h</text:p></style:header></style:master-page>`
	rows := `<table:table table:name="One" table:print-ranges="One.A1:One.C9">
		<table:table-column table:style-name="co1" table:number-columns-repeated="3"/>
		<table:table-header-rows><table:table-row table:style-name="ro1">
			<table:table-cell table:style-name="ce1" office:value-type="string"><text:p>head</text:p></table:table-cell>
			<table:table-cell table:style-name="ce1" office:value-type="string" table:number-columns-spanned="2"><text:p>wide</text:p></table:table-cell>
			<table:covered-table-cell/>
		</table:table-row></table:table-header-rows>
		<table:table-row table:style-name="ro1">
			<table:table-cell table:style-name="ce1" office:value-type="float" office:value="12.5"><text:p>12.50</text:p></table:table-cell>
			<table:table-cell table:style-name="ce3" office:value-type="date" office:date-value="2024-03-01"><text:p>01/03/2024</text:p></table:table-cell>
			<table:table-cell office:value-type="string"><text:p><text:span text:style-name="T1">a</text:span><text:s text:c="2"/>b</text:p></table:table-cell>
		</table:table-row>
		<table:table-row table:style-name="ro1" table:number-rows-repeated="5">
			<table:table-cell office:value-type="boolean" office:boolean-value="true"><text:p>TRUE</text:p></table:table-cell>
			<table:table-cell office:value-type="string"><text:p><text:line-break/>x</text:p></table:table-cell>
		</table:table-row>
	</table:table>
	<table:table table:name="Two"><table:table-row><table:table-cell office:value-type="string"><text:p>z</text:p></table:table-cell></table:table-row></table:table>`
	return ods(t, auto, rows)
}

// TestCutFiles cuts a workbook at many lengths: every piece must come back with
// soon, and none may panic.
func TestCutFiles(t *testing.T) {
	in := rich(t)
	lengths := map[int]bool{}
	for n := 0; n <= len(in); n++ {
		if n < 400 || n%37 == 0 {
			lengths[n] = true
		}
	}
	for n := range lengths {
		start := time.Now()
		if _, err := ToXlsx(in[:n]); err != nil && !errors.Is(err, ooxml.ErrBroken) && !errors.Is(err, ooxml.ErrTooBig) {
			t.Errorf("%d bytes: %v", n, err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("%d bytes took %v", n, d)
		}
	}
}

// TestCorruptParts breaks the unpacked XML parts at random and packs them
// again: the result must not panic.
func TestCorruptParts(t *testing.T) {
	in := rich(t)
	parts := xslt(t, in)
	names := []string{"content.xml", "styles.xml"}
	rnd := rand.New(rand.NewSource(7))
	for i := 0; i < 300; i++ {
		hurt := map[string]string{}
		for _, name := range names {
			text := []byte(parts[name])
			for flips := 1 + rnd.Intn(8); flips > 0 && len(text) > 0; flips-- {
				at := rnd.Intn(len(text))
				text[at] = byte(rnd.Intn(256))
			}
			hurt[name] = string(text)
		}
		hurt["mimetype"] = parts["mimetype"]
		hurt["META-INF/manifest.xml"] = parts["META-INF/manifest.xml"]
		start := time.Now()
		out, err := ToXlsx(zipOf(t, hurt))
		if err != nil && !errors.Is(err, ooxml.ErrBroken) && !errors.Is(err, ooxml.ErrTooBig) {
			t.Fatalf("case %d: %v", i, err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("case %d took %v", i, d)
		}
		if err == nil { // a file that reads must give a sound result
			xslt(t, out)
		}
	}
}

// TestBoundCells stops a file that asks for more cells than a print job may
// take.
func TestBoundCells(t *testing.T) {
	// 100 rows of 16384 cells with a value each is more than a print job takes
	in := ods(t, ``, `<table:table table:name="S"><table:table-row table:number-rows-repeated="100">
		<table:table-cell office:value-type="float" office:value="1" table:number-columns-repeated="16384"><text:p>1</text:p></table:table-cell>
		</table:table-row></table:table>`)
	if _, err := ToXlsx(in); !errors.Is(err, ooxml.ErrTooBig) {
		t.Errorf("got %v, want ErrTooBig", err)
	}
}

// TestBoundMerge stops a small file that asks for a huge merged range.
func TestBoundMerge(t *testing.T) {
	in := ods(t, ``, `<table:table table:name="S"><table:table-row>
		<table:table-cell office:value-type="string" table:number-columns-spanned="16384" table:number-rows-spanned="1048576"><text:p>x</text:p></table:table-cell>
		</table:table-row></table:table>`)
	if _, err := ToXlsx(in); !errors.Is(err, ooxml.ErrTooBig) {
		t.Errorf("got %v, want ErrTooBig", err)
	}
}

// TestBoundDepth stops a file that nests elements too deep.
func TestBoundDepth(t *testing.T) {
	var deep strings.Builder
	deep.WriteString(`<table:table table:name="S"><table:table-row><table:table-cell office:value-type="string"><text:p>`)
	for i := 0; i < 400; i++ {
		deep.WriteString(`<text:span>`)
	}
	deep.WriteString(`x`)
	for i := 0; i < 400; i++ {
		deep.WriteString(`</text:span>`)
	}
	deep.WriteString(`</text:p></table:table-cell></table:table-row></table:table>`)
	if _, err := ToXlsx(ods(t, ``, deep.String())); !errors.Is(err, ooxml.ErrTooBig) {
		t.Errorf("got %v, want ErrTooBig", err)
	}
}

// TestEmptyTailCostsNothing reads a file whose rows and columns repeat a
// million times with nothing in them.
func TestEmptyTailCostsNothing(t *testing.T) {
	in := ods(t, ``, `<table:table table:name="S">
		<table:table-column table:number-columns-repeated="16384"/>
		<table:table-row><table:table-cell office:value-type="string"><text:p>one</text:p></table:table-cell>
			<table:table-cell table:number-columns-repeated="16383"/></table:table-row>
		<table:table-row table:number-rows-repeated="1048576"/>
	</table:table>`)
	start := time.Now()
	out, err := ToXlsx(in)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the tail was walked: %v", d)
	}
	parts := xslt(t, out)
	sheet := parts["xl/worksheets/sheet1.xml"]
	if n := strings.Count(sheet, "<c "); n != 1 {
		t.Errorf("%d cells written, want 1:\n%s", n, sheet)
	}
	if !strings.Contains(sheet, `<dimension ref="A1:A1"/>`) {
		t.Errorf("the sheet grew a tail:\n%s", sheet)
	}
}

// TestStyledTailIsClipped writes a background far beyond the cells that hold
// something: it is not printed, and it costs nothing.
func TestStyledTailIsClipped(t *testing.T) {
	auto := `<style:style style:name="ce1" style:family="table-cell"><style:table-cell-properties fo:background-color="#123456"/></style:style>`
	in := ods(t, auto, `<table:table table:name="S"><table:table-row>
		<table:table-cell table:style-name="ce1" office:value-type="string"><text:p>x</text:p></table:table-cell>
		<table:table-cell table:style-name="ce1" table:number-columns-repeated="16383"/>
		<table:table-row table:number-rows-repeated="1000"/>
	</table:table></table:table>`)
	parts := convert(t, in)
	sheet := parts["xl/worksheets/sheet1.xml"]
	if n := strings.Count(sheet, "<c "); n != 1 {
		t.Errorf("%d cells written, want 1:\n%s", n, sheet)
	}
}

// TestZipLimits checks that a part that unpacks to more than a print job may
// take is refused.
func TestZipLimits(t *testing.T) {
	if testing.Short() {
		t.Skip("it unpacks 300 MB")
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("content.xml")
	chunk := bytes.Repeat([]byte(" "), 1<<20)
	for i := 0; i < 300; i++ {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	z.Close()
	if _, err := ToXlsx(b.Bytes()); err == nil {
		t.Error("a 300 MB part was taken")
	}
}

func TestNotANumber(t *testing.T) {
	for _, v := range []string{"NaN", "-Inf", "1e999", "-7"} {
		convert(t, ods(t, `<number:number-style style:name="N1"><number:number number:decimal-places="`+v+`" number:min-integer-digits="`+v+`"/></number:number-style><style:style style:name="c" style:family="table-cell" style:data-style-name="N1"/>`,
			`<table:table table:name="A"><table:table-row><table:table-cell table:style-name="c" table:number-columns-repeated="`+v+`" office:value-type="float" office:value="1"/></table:table-row></table:table>`))
	}
}
