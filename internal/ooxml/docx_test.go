package ooxml

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

// unpack opens the .docx and gives its parts by name.
func unpack(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = b
	}
	return parts
}

func TestDocxWrite(t *testing.T) {
	var d Docx
	d.Body.WriteString(`<w:p><w:r><w:t>Hello</w:t></w:r></w:p>`)
	data, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := unpack(t, data)

	// The essential parts exist.
	for _, name := range []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"word/document.xml",
		"word/_rels/document.xml.rels",
		"word/styles.xml",
		"word/settings.xml",
	} {
		if _, ok := parts[name]; !ok {
			t.Errorf("part %s missing", name)
		}
	}

	// The body text is in the document.
	doc := string(parts["word/document.xml"])
	if !strings.Contains(doc, "<w:t>Hello</w:t>") {
		t.Errorf("body text missing: %s", doc)
	}

	// Every XML part parses.
	for name, body := range parts {
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		for dec := xml.NewDecoder(bytes.NewReader(body)); ; {
			if _, err := dec.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Errorf("%s: %v", name, err)
				break
			}
		}
	}
}

func TestDocxPicture(t *testing.T) {
	var d Docx
	// A minimal PNG: just the signature is enough for pictureKind.
	png := []byte("\x89PNG\r\n\x1a\n")
	id1 := d.Picture("source1", png)
	if id1 == "" {
		t.Fatal("no relationship id for a PNG")
	}
	// The same source gives the same id and stores the picture once.
	id2 := d.Picture("source1", png)
	if id1 != id2 {
		t.Errorf("same source gave %q and %q", id1, id2)
	}
	// A different source gives a different id and a second copy.
	id3 := d.Picture("source2", png)
	if id1 == id3 {
		t.Errorf("different sources gave the same id %q", id1)
	}
	// An unknown kind gives no id.
	if id := d.Picture("source3", []byte("garbage")); id != "" {
		t.Errorf("garbage gave id %q", id)
	}

	data, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := unpack(t, data)
	// Two sources, two media files.
	var media []string
	for name := range parts {
		if strings.HasPrefix(name, "word/media/") {
			media = append(media, name)
		}
	}
	if len(media) != 2 {
		t.Errorf("got %d media files, want 2", len(media))
	}
	// The relationships name the pictures.
	rels := string(parts["word/_rels/document.xml.rels"])
	if !strings.Contains(rels, "image") {
		t.Errorf("no image relationship: %s", rels)
	}
}

func TestDocxChart(t *testing.T) {
	var d Docx
	id := d.Chart([]byte("<c:chartSpace/>"))
	if id == "" {
		t.Fatal("no relationship id for a chart")
	}
	data, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := unpack(t, data)
	if _, ok := parts["word/charts/chart1.xml"]; !ok {
		t.Error("chart part missing")
	}
	rels := string(parts["word/_rels/document.xml.rels"])
	if !strings.Contains(rels, "chart") {
		t.Errorf("no chart relationship: %s", rels)
	}
}

func TestDocxTheme(t *testing.T) {
	var d Docx
	theme := []byte(`<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"/>`)
	data, err := d.Bytes(theme)
	if err != nil {
		t.Fatal(err)
	}
	parts := unpack(t, data)
	if _, ok := parts["word/theme/theme1.xml"]; !ok {
		t.Error("theme part missing")
	}
	types := string(parts["[Content_Types].xml"])
	if !strings.Contains(types, "theme") {
		t.Errorf("theme content type missing: %s", types)
	}
}

func TestDocxTooBig(t *testing.T) {
	var d Docx
	// Fill the body past maxOutput.
	d.Body.Write(bytes.Repeat([]byte("x"), maxOutput+1))
	if _, err := d.Bytes(nil); err != ErrTooBig {
		t.Errorf("got %v, want ErrTooBig", err)
	}
}

func TestEscape(t *testing.T) {
	for input, want := range map[string]string{
		"plain":           "plain",
		"a<b>&c\"d\"":     "a&lt;b&gt;&amp;c&quot;d&quot;",
		"tab\there":       "tab\there",
		"line\nbreak":     "line\nbreak",
		"control\x01char": "controlchar", // XML forbids this
		"\uFFFE":          "",            // XML forbids this
		"\uFFFF":          "",            // XML forbids this
	} {
		if got := Escape(input); got != want {
			t.Errorf("Escape(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestPictureKind(t *testing.T) {
	for data, want := range map[string]string{
		"\x89PNG\r\n\x1a\n...": "png",
		"\xFF\xD8\xFF\xE0...":  "jpeg",
		"GIF8...":              "gif",
		"BM...":                "bmp",
		"II*\x00...":           "tiff",
		"MM\x00*...":           "tiff",
		"\xD7\xCD\xC6\x9A...":  "wmf",
		"\x01\x00\x09\x00...":  "wmf",
		"garbage":              "",
		"":                     "",
	} {
		if got := pictureKind([]byte(data)); got != want {
			t.Errorf("pictureKind(%q) = %q, want %q", data, got, want)
		}
	}
	// EMF: " EMF" at offset 40.
	emf := make([]byte, 48)
	copy(emf[40:], " EMF")
	if got := pictureKind(emf); got != "emf" {
		t.Errorf("pictureKind(EMF) = %q, want emf", got)
	}
}

func TestDocxID(t *testing.T) {
	var d Docx
	if id := d.ID(); id != 1 {
		t.Errorf("first ID is %d", id)
	}
	if id := d.ID(); id != 2 {
		t.Errorf("second ID is %d", id)
	}
}

func TestDocxEdges(t *testing.T) {
	var d Docx
	d.Body.WriteString(`<w:p/>`)
	d.Footnotes.WriteString(`<w:footnote w:id="1"/>`)
	header, footer := d.Header([]byte(`<w:p/>`)), d.Footer([]byte(`<w:p/>`))
	out, err := d.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	rels, err := f.Rels("word/document.xml")
	if err != nil || rels[header] != (Rel{"header", "word/header1.xml"}) || rels[footer] != (Rel{"footer", "word/footer2.xml"}) {
		t.Fatalf("%v %v", err, rels)
	}
	for _, name := range []string{"word/header1.xml", "word/footer2.xml", "word/footnotes.xml"} {
		if n, err := f.XML(name); err != nil || len(n.Kids) != 1 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
