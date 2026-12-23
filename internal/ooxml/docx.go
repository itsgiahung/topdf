package ooxml

import (
	"archive/zip"
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxOutput = 256 << 20
	head      = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	names     = ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"` +
		` xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"` +
		` xmlns:wpg="http://schemas.microsoft.com/office/word/2010/wordprocessingGroup" xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"`
)

// Docx gathers a .docx. Body is the content of w:body, written by the caller;
// the prefixes w, r, wp, a, pic, wps, wpg and c are declared.
type Docx struct {
	Body bytes.Buffer
	// Footnotes is the content of w:footnotes, Endnotes that of w:endnotes; ids
	// start at 1.
	Footnotes, Endnotes bytes.Buffer
	// EvenOdd says that headers of even pages differ from those of odd ones.
	EvenOdd bool
	// Minor is the font of the text of charts, for a document without a theme.
	Minor  string
	fonts  map[string]string // what fonts look like, by name
	parts  []part
	rels   strings.Builder
	images strings.Builder   // those of rels that a header or a note may use too
	edges  []string          // "header" or "footer", by number
	have   map[string]string // name of a picture part it came from → relationship
	ids    int
	size   int
}

type part struct {
	name string
	data []byte
}

// Font tells what a font looks like, for a computer that does not have it:
// "roman" has serifs, "swiss" has none, "modern" is of one width.
func (d *Docx) Font(name, family string) {
	if d.fonts == nil {
		d.fonts = map[string]string{}
	}
	if family != "roman" && family != "swiss" && family != "modern" {
		family = "auto"
	}
	if old := d.fonts[name]; name != "" && len(d.fonts) < 2000 && (old == "" || old == "auto") {
		d.fonts[name] = family
	}
}

// ID gives a new number for wp:docPr.
func (d *Docx) ID() int {
	d.ids++
	return d.ids
}

// Known gives the r:embed of a picture that Picture has already seen, so that
// its part need not be unpacked again.
func (d *Docx) Known(from string) (id string, ok bool) {
	id, ok = d.have[from]
	return id, ok
}

// Picture adds a picture and gives its r:embed. from names the part it came
// from, so one used on many pages is stored once. "" means a type that no
// document may hold.
func (d *Docx) Picture(from string, data []byte) string {
	if id, ok := d.have[from]; ok {
		return id
	}
	kind := pictureKind(data)
	id := ""
	if kind != "" {
		id = d.add("image", fmt.Sprintf("media/image%d.%s", len(d.parts)+1, kind), data)
	}
	if d.have == nil {
		d.have = map[string]string{}
	}
	d.have[from] = id
	return id
}

// Chart adds a chart part and gives its r:id.
func (d *Docx) Chart(xml []byte) string {
	return d.add("chart", fmt.Sprintf("charts/chart%d.xml", len(d.parts)+1), xml)
}

// Header adds a header, given as the content of w:hdr, and gives its r:id.
func (d *Docx) Header(xml []byte) string { return d.edge("header", "hdr", xml) }

// Footer does the same for w:ftr.
func (d *Docx) Footer(xml []byte) string { return d.edge("footer", "ftr", xml) }

func (d *Docx) edge(kind, tag string, xml []byte) string {
	d.edges = append(d.edges, kind)
	return d.add(kind, fmt.Sprintf("%s%d.xml", kind, len(d.edges)), wrapped(tag, xml))
}

func wrapped(tag string, body []byte) []byte {
	return slices.Concat([]byte(head+`<w:`+tag+names+`>`), body, []byte(`</w:`+tag+`>`))
}

func (d *Docx) add(kind, name string, data []byte) string {
	d.parts = append(d.parts, part{"word/" + name, data})
	d.size += len(data)
	id := fmt.Sprintf("rId%d", len(d.parts))
	rel := fmt.Sprintf(`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/%s" Target="%s"/>`, id, kind, name)
	d.rels.WriteString(rel)
	if kind == "image" {
		d.images.WriteString(rel)
	}
	return id
}

func pictureKind(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n")):
		return "png"
	case bytes.HasPrefix(b, []byte("\xFF\xD8\xFF")):
		return "jpeg"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return "gif"
	case bytes.HasPrefix(b, []byte("BM")):
		return "bmp"
	case bytes.HasPrefix(b, []byte("II*\x00")), bytes.HasPrefix(b, []byte("MM\x00*")):
		return "tiff"
	case len(b) > 44 && string(b[40:44]) == " EMF":
		return "emf"
	case bytes.HasPrefix(b, []byte("\xD7\xCD\xC6\x9A")), bytes.HasPrefix(b, []byte("\x01\x00\x09\x00")):
		return "wmf"
	}
	return ""
}

// Bytes packs the document. theme may be nil; else its colours reach the charts.
func (d *Docx) Bytes(theme []byte) ([]byte, error) {
	notes := [2]*bytes.Buffer{&d.Footnotes, &d.Endnotes}
	for i, kind := range [2]string{"footnotes", "endnotes"} {
		if notes[i].Len() > 0 {
			d.add(kind, kind+".xml", wrapped(kind, notes[i].Bytes()))
		}
	}
	if len(d.fonts) > 0 {
		var fonts strings.Builder
		for _, name := range slices.Sorted(maps.Keys(d.fonts)) {
			fonts.WriteString(`<w:font w:name="` + Escape(name) + `"><w:family w:val="` + d.fonts[name] + `"/></w:font>`)
		}
		d.add("fontTable", "fontTable.xml", wrapped("fonts", []byte(fonts.String())))
	}
	if d.Body.Len()+d.size > maxOutput {
		return nil, ErrTooBig
	}
	if theme == nil && d.Minor != "" {
		theme = []byte(head + `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:themeElements><a:fontScheme name=""><a:minorFont><a:latin typeface="` +
			Escape(d.Minor) + `"/></a:minorFont></a:fontScheme></a:themeElements></a:theme>`)
	}
	if theme != nil {
		d.add("theme", "theme/theme1.xml", theme)
	}
	var types strings.Builder
	types.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`)
	for _, k := range [][2]string{{"png", "png"}, {"jpeg", "jpeg"}, {"gif", "gif"}, {"bmp", "bmp"}, {"tiff", "tiff"}, {"emf", "x-emf"}, {"wmf", "x-wmf"}} {
		types.WriteString(`<Default Extension="` + k[0] + `" ContentType="image/` + k[1] + `"/>`)
	}
	for _, o := range [][2]string{{"document", "wordprocessingml.document.main"}, {"styles", "wordprocessingml.styles"}, {"settings", "wordprocessingml.settings"}} {
		types.WriteString(`<Override PartName="/word/` + o[0] + `.xml" ContentType="application/vnd.openxmlformats-officedocument.` + o[1] + `+xml"/>`)
	}
	if theme != nil {
		types.WriteString(`<Override PartName="/word/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>`)
	}
	for i, kind := range d.edges {
		types.WriteString(fmt.Sprintf(`<Override PartName="/word/%s%d.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.%s+xml"/>`, kind, i+1, kind))
	}
	if len(d.fonts) > 0 {
		types.WriteString(`<Override PartName="/word/fontTable.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml"/>`)
	}
	for i, kind := range [2]string{"footnotes", "endnotes"} {
		if notes[i].Len() > 0 {
			types.WriteString(`<Override PartName="/word/` + kind + `.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.` + kind + `+xml"/>`)
		}
	}
	const w = ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	const rel = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	const kind = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	var failed error
	put := func(name string, text ...[]byte) {
		f, err := z.Create(name)
		for _, t := range text {
			if err == nil {
				_, err = f.Write(t)
			}
		}
		if err != nil {
			failed = err
		}
	}
	put("[Content_Types].xml", []byte(head+types.String()+`</Types>`))
	put("_rels/.rels", []byte(head+rel+`<Relationship Id="rId1" Type="`+kind+`officeDocument" Target="word/document.xml"/></Relationships>`))
	put("word/_rels/document.xml.rels", []byte(head+rel+d.rels.String()+
		`<Relationship Id="styles" Type="`+kind+`styles" Target="styles.xml"/><Relationship Id="settings" Type="`+kind+`settings" Target="settings.xml"/></Relationships>`))
	put("word/styles.xml", []byte(head+`<w:styles`+w+`><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/><w:sz w:val="20"/></w:rPr></w:rPrDefault>`+
		`<w:pPrDefault><w:pPr><w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults></w:styles>`))
	evenOdd := ""
	if d.EvenOdd {
		evenOdd = `<w:evenAndOddHeaders/>`
	}
	put("word/settings.xml", []byte(head+`<w:settings`+w+`>`+evenOdd+`<w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`))
	put("word/document.xml", []byte(head+`<w:document`+names+`><w:body>`), d.Body.Bytes(), []byte(`</w:body></w:document>`))
	for _, p := range d.parts {
		put(p.name, p.data)
		if strings.HasSuffix(p.name, ".xml") && bytes.Contains(p.data, []byte(` r:embed="`)) {
			put("word/_rels/"+strings.TrimPrefix(p.name, "word/")+".rels", []byte(head+rel+d.images.String()+`</Relationships>`))
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), failed
}

// Escape makes a string safe between tags and inside quotes. Characters that
// XML forbids are dropped.
func Escape(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r < ' ' && r != '\t' && r != '\n', r == 0xFFFE, r == 0xFFFF:
		case r == utf8.RuneError && !strings.HasPrefix(s[i:], "\uFFFD"):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
