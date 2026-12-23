package odppptx

import (
	"archive/zip"
	"bytes"
	"io"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// parts is what a file of the tests holds.
type parts map[string]string

// nsDecl is the set of names that the parts of a test file use.
const nsDecl = ` xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"` +
	` xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0"` +
	` xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0"` +
	` xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0"` +
	` xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0"` +
	` xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0"` +
	` xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0"` +
	` xmlns:xlink="http://www.w3.org/1999/xlink"` +
	` xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0"` +
	` xmlns:loext="urn:org:documentfoundation:names:experimental:office:xmlns:loext:1.0"`

// file is a presentation of the tests, built piece by piece.
type file struct {
	fonts   string // office:font-face-decls of content.xml
	autoC   string // office:automatic-styles of content.xml
	common  string // office:styles of styles.xml
	autoS   string // office:automatic-styles of styles.xml
	masters string // office:master-styles of styles.xml
	pages   []string
	more    parts // more parts: pictures, a manifest
}

// newFile is a presentation of one master, on paper of 10 by 7.5 inches.
func newFile() *file {
	return &file{
		autoS:   layout("PM", "10in", "7.5in"),
		masters: `<style:master-page style:name="Master" style:page-layout-name="PM"/>`,
	}
}

// layout is a page layout of the size given.
func layout(name, w, h string) string {
	return `<style:page-layout style:name="` + name + `"><style:page-layout-properties fo:page-width="` +
		w + `" fo:page-height="` + h + `"/></style:page-layout>`
}

// page adds a page that uses the master and holds body.
func (f *file) page(attrs, body string) *file {
	f.pages = append(f.pages, `<draw:page draw:name="p" draw:master-page-name="Master"`+attrs+`>`+
		body+`</draw:page>`)
	return f
}

// zip packs the file as an .odp.
func (f *file) zip(t *testing.T) []byte {
	t.Helper()
	p := parts{
		"content.xml": `<?xml version="1.0" encoding="UTF-8"?><office:document-content` + nsDecl + `>` +
			fonts(f) + `<office:automatic-styles>` + f.autoC + `</office:automatic-styles>` +
			`<office:body><office:presentation>` + strings.Join(f.pages, "") + `</office:presentation>` +
			`</office:body></office:document-content>`,
		"styles.xml": `<?xml version="1.0" encoding="UTF-8"?><office:document-styles` + nsDecl + `>` +
			`<office:styles>` + f.common + `</office:styles><office:automatic-styles>` + f.autoS +
			`</office:automatic-styles><office:master-styles>` + f.masters +
			`</office:master-styles></office:document-styles>`,
	}
	for name, text := range f.more {
		p[name] = text
	}
	return zipParts(t, p)
}

func fonts(f *file) string {
	if f.fonts == "" {
		return ""
	}
	return `<office:font-face-decls>` + f.fonts + `</office:font-face-decls>`
}

// zipParts packs the parts given, always in the same order of names.
func zipParts(t *testing.T, p parts) []byte {
	t.Helper()
	names := make([]string, 0, len(p))
	for name := range p {
		names = append(names, name)
	}
	sort.Strings(names)
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, name := range names {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, p[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// result is the package that a test converted, unpacked.
type result struct {
	t     *testing.T
	parts map[string]string
}

// convert turns an .odp into its .pptx and unpacks that.
func convert(t *testing.T, data []byte) *result {
	t.Helper()
	start := time.Now()
	out, err := ToPptx(data)
	if err != nil {
		t.Fatalf("ToPptx: %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("ToPptx took %v", took)
	}
	z, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatalf("the result is not a zip: %v", err)
	}
	r := &result{t: t, parts: map[string]string{}}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		r.parts[f.Name] = string(b)
	}
	return r
}

// part gives one part of the result.
func (r *result) part(name string) string {
	r.t.Helper()
	text, ok := r.parts[name]
	if !ok {
		r.t.Fatalf("the result has no %s", name)
	}
	return text
}

// slide gives the part of the slide with that number.
func (r *result) slide(n int) string {
	return r.part("ppt/slides/slide" + strconv.Itoa(n) + ".xml")
}

// want says that a text holds a piece of it.
func want(t *testing.T, got, sub string) {
	t.Helper()
	if !strings.Contains(got, sub) {
		t.Fatalf("%s is missing from\n%s", sub, got)
	}
}

// not says that a text holds nothing of a piece of it.
func not(t *testing.T, got, sub string) {
	t.Helper()
	if strings.Contains(got, sub) {
		t.Fatalf("%s should not be there:\n%s", sub, got)
	}
}

func TestPagesSizeAndHidden(t *testing.T) {
	f := newFile()
	f.autoS = layout("PM", "12in", "9in")
	f.page("", "").page(` presentation:visibility="hidden"`, "").page("", "")
	r := convert(t, f.zip(t))
	want(t, r.part("ppt/presentation.xml"), `<p:sldSz cx="10972800" cy="8229600"/>`)
	for n := 1; n <= 3; n++ {
		want(t, r.slide(n), `<p:spTree>`)
	}
	want(t, r.slide(2), ` show="0"`)
	not(t, r.slide(1), ` show=`)
	not(t, r.slide(3), ` show=`)
}

func TestOneEmptyLayoutAndMaster(t *testing.T) {
	f := newFile().page("", frame("", "<text:p>one</text:p>"))
	r := convert(t, f.zip(t))
	want(t, r.part("ppt/slideLayouts/slideLayout1.xml"), `<p:sldLayout`)
	want(t, r.part("ppt/slideMasters/slideMaster1.xml"), `<p:sldMaster`)
	want(t, r.part("ppt/slides/_rels/slide1.xml.rels"),
		`Target="../slideLayouts/slideLayout1.xml"`)
	want(t, r.slide(1), `<a:t>one</a:t>`)
}
