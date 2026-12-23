package msdoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/odraw"
)

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // also replaces characters XML forbids
	return b.String()
}

const (
	namespaces = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
		`xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" ` +
		`xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ` +
		`xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" ` +
		`xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape" xmlns:wpg="http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"`
	header       = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	relationship = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	twip         = 635 // in the units of drawings
)

// writer collects the files of the .docx.
type writer struct {
	files  map[string][]byte
	links  map[string][]string // relationships by file
	types  []string
	media  map[string]string // names of the pictures already kept
	part   string            // the file being written
	id     int
	nested int
	fields []field

	shapes  map[int]shape
	store   []odraw.Record
	anchors map[int]anchor // floating drawings, by character
	boxes   map[int][2]int // text of text boxes, by shape
	notes   map[int]string // marks of notes, by character
}

type field struct{ shown, instruction bool }

type anchor struct {
	id                       int
	left, top, right, bottom int
	flags                    int
}

func (o *writer) link(kind, target string) string {
	o.links[o.part] = append(o.links[o.part], fmt.Sprintf(`Type="%s%s" Target="%s"`, relationship, kind, target))
	return fmt.Sprintf("rId%d", len(o.links[o.part]))
}

// add writes a further file of the document and gives its relationship number.
func (o *writer) add(kind, name, root string, body func() string) string {
	outer := o.part
	o.part = name
	o.fields = nil
	text := body()
	o.part = outer
	o.fields = nil
	o.files["word/"+name+".xml"] = []byte(header + "<w:" + root + " " + namespaces + ">" + text + "</w:" + root + ">")
	o.types = append(o.types, fmt.Sprintf(`<Override PartName="/word/%s.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.%s+xml"/>`, name, kind))
	return o.link(kind, name+".xml")
}

func (d *doc) write() ([]byte, error) {
	d.out = writer{files: map[string][]byte{}, links: map[string][]string{}, media: map[string]string{}, part: "document",
		anchors: map[int]anchor{}, boxes: map[int][2]int{}, notes: map[int]string{}}
	o := &d.out
	o.shapes, o.store = d.shapes()

	// The parts of the text, one after the other.
	size := func(n int) int { return cfb.U32(d.main, 76+n*4) }
	notes := size(0)
	heads := notes + size(1)
	ends := heads + size(2) + size(4)
	boxes := ends + size(5)
	headBoxes := boxes + size(6)

	for _, a := range []struct{ part, from int }{{40, 0}, {41, heads}} {
		each(d.part(a.part), 26, func(from, _ int, b []byte) {
			o.anchors[a.from+from] = anchor{cfb.U32(b, 0), cfb.I32(b, 4), cfb.I32(b, 8), cfb.I32(b, 12), cfb.I32(b, 16), cfb.U16(b, 20)}
		})
	}
	for _, a := range []struct{ part, from int }{{56, boxes}, {58, headBoxes}} {
		each(d.part(a.part), 22, func(from, to int, b []byte) {
			if id := cfb.U32(b, 14); id != 0 {
				o.boxes[id] = [2]int{a.from + from, a.from + to}
			}
		})
	}
	for _, n := range []struct {
		refs, texts, from int
		kind              string
	}{{2, 3, notes, "footnote"}, {46, 47, ends, "endnote"}} {
		texts := d.part(n.texts)
		var b strings.Builder
		count := 0
		o.fields = nil
		each(d.part(n.refs), 2, func(at, _ int, _ []byte) {
			from, to := n.from+cfb.U32(texts, count*4), n.from+cfb.U32(texts, count*4+4)
			count++
			o.notes[at] = fmt.Sprintf(`<w:%sReference w:id="%d"/>`, n.kind, count)
			o.part = n.kind + "s"
			fmt.Fprintf(&b, `<w:%s w:id="%d">%s</w:%s>`, n.kind, count, d.blocks(from, to), n.kind)
			o.part = "document"
		})
		if count > 0 {
			o.add(n.kind+"s", n.kind+"s", n.kind+"s", b.String)
		}
	}
	if len(d.uses) > 0 {
		o.add("numbering", "numbering", "numbering", d.numbering)
	}
	if cfb.U8(d.part(31), 0)&1 != 0 {
		o.add("settings", "settings", "settings", func() string { return "<w:evenAndOddHeaders/>" })
	}

	if len(d.faces) > 0 {
		o.add("fontTable", "fontTable", "fonts", func() string {
			var b strings.Builder
			for _, name := range slices.Sorted(maps.Keys(d.faces)) {
				fmt.Fprintf(&b, `<w:font w:name="%s"><w:family w:val="%s"/></w:font>`, escape(name), d.faces[name])
			}
			return b.String()
		})
	}

	// Without these a reader takes the looks of a new document, not of an old one.
	o.add("styles", "styles", "styles", func() string {
		return `<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="Times New Roman" w:cs="Times New Roman"/><w:sz w:val="20"/><w:szCs w:val="20"/></w:rPr></w:rPrDefault>` +
			`<w:pPrDefault><w:pPr><w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
			`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>`
	})

	body := d.sections(notes, heads)
	o.files["word/document.xml"] = []byte(header + "<w:document " + namespaces + "><w:body>" + body + "</w:body></w:document>")
	return o.pack()
}

// each visits a list of positions with data of a fixed size for each.
func each(plc []byte, size int, visit func(from, to int, data []byte)) {
	n := (len(plc) - 4) / (4 + size)
	for i := range max(n, 0) {
		visit(cfb.U32(plc, i*4), cfb.U32(plc, i*4+4), plc[(n+1)*4+i*size:][:size])
	}
}

func (o *writer) pack() ([]byte, error) {
	o.files["[Content_Types].xml"] = []byte(header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
		`<Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="bmp" ContentType="image/bmp"/><Default Extension="tiff" ContentType="image/tiff"/><Default Extension="emf" ContentType="image/x-emf"/><Default Extension="wmf" ContentType="image/x-wmf"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		strings.Join(o.types, "") + `</Types>`)
	rels := func(links []string) []byte {
		var b strings.Builder
		b.WriteString(header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
		for i, l := range links {
			fmt.Fprintf(&b, `<Relationship Id="rId%d" %s/>`, i+1, l)
		}
		b.WriteString(`</Relationships>`)
		return []byte(b.String())
	}
	o.files["_rels/.rels"] = rels([]string{`Type="` + relationship + `officeDocument" Target="word/document.xml"`})
	for part, links := range o.links {
		o.files["word/_rels/"+part+".xml.rels"] = rels(links)
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(o.files)) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store}) // read back at once
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(o.files[name]); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return out.Bytes(), err
}

func (d *doc) numbering() string {
	var b, uses strings.Builder
	for i, use := range d.uses {
		fmt.Fprintf(&b, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="multilevel"/>`, use.id)
		for n := range 9 {
			l := d.listLevel(i+1, n)
			if l == nil {
				break
			}
			var text strings.Builder
			for _, r := range l.text {
				if r < 9 {
					fmt.Fprintf(&text, "%%%d", r+1)
				} else {
					text.WriteRune(r)
				}
			}
			kind := map[int]string{0: "decimal", 1: "upperRoman", 2: "lowerRoman", 3: "upperLetter", 4: "lowerLetter", 5: "ordinal", 22: "decimalZero", 23: "bullet", 255: "none"}[l.kind]
			if kind == "" {
				kind = "decimal"
			}
			look := char{size: 0, font: -1, fontAsia: -1, fontElse: -1}.apply(d, l.chars, char{})
			looks := strings.Replace(look.xml(d), `<w:sz w:val="0"/>`, "", 1)
			fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="%d"/><w:numFmt w:val="%s"/><w:suff w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="%s"/>%s</w:lvl>`,
				n, l.start, kind, [3]string{"tab", "space", "nothing"}[min(l.follow, 2)], escape(text.String()), [4]string{"left", "center", "right", "left"}[l.align], looks)
		}
		b.WriteString(`</w:abstractNum>`)
		fmt.Fprintf(&uses, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/>`, i+1, use.id)
		for _, n := range slices.Sorted(maps.Keys(use.starts)) {
			fmt.Fprintf(&uses, `<w:lvlOverride w:ilvl="%d"><w:startOverride w:val="%d"/></w:lvlOverride>`, n, use.starts[n])
		}
		uses.WriteString(`</w:num>`)
	}
	return b.String() + uses.String()
}

// sections writes the main text, section by section.
func (d *doc) sections(end, heads int) string {
	var b strings.Builder
	stories := d.part(11)
	n := 0
	last := (len(d.part(6)) - 4) / 16
	each(d.part(6), 12, func(from, to int, sed []byte) {
		to = min(to, end)
		at := cfb.U32(sed, 2)
		page := d.section(cfb.Cut(d.main, at+2, cfb.U16(d.main, at)), func(kind, name string, k int) string {
			i := 6 + n*6 + k
			if len(stories) < (i+2)*4 {
				return ""
			}
			from, to := heads+cfb.U32(stories, i*4), heads+cfb.U32(stories, i*4+4)-1
			if to <= from { // the same as in the section before
				return ""
			}
			id := d.out.add(kind, fmt.Sprintf("%s%d", kind, i), map[string]string{"header": "hdr", "footer": "ftr"}[kind], func() string { return d.blocks(from, to) })
			return fmt.Sprintf(`<w:%sReference w:type="%s" r:id="%s"/>`, kind, name, id)
		})
		n++
		d.out.fields = nil
		if n == last {
			b.WriteString(d.blocks(from, to) + page)
			return
		}
		b.WriteString(d.blocks(from, to))
		b.WriteString("<w:p><w:pPr><w:spacing w:before=\"0\" w:after=\"0\" w:line=\"20\" w:lineRule=\"exact\"/>" + page + "</w:pPr></w:p>")
	})
	if n == 0 {
		return d.blocks(0, end)
	}
	return b.String()
}

func (d *doc) section(list []byte, story func(kind, name string, k int) string) string {
	kind, first, columns, gap, wide := 2, false, 1, 720, false
	widths, gaps := map[int]int{}, map[int]int{} // of columns that differ
	width, height, left, right, top, bottom, head, foot, gutter := 12240, 15840, 1800, 1800, 1440, 1440, 720, 720, 0
	start, restart, format := 1, false, 0
	sprms(list, func(op int, arg []byte) {
		v := cfb.U16(arg, 0)
		switch op {
		case 0x3009:
			kind = int(arg[0])
		case 0x300A:
			first = arg[0] != 0
		case 0x500B:
			columns = v + 1
		case 0x900C:
			gap = v
		case 0xF203:
			widths[int(arg[0])] = cfb.U16(arg, 1)
		case 0xF204:
			gaps[int(arg[0])] = cfb.U16(arg, 1)
		case 0x301D:
			wide = arg[0] == 2
		case 0xB01F:
			width = v
		case 0xB020:
			height = v
		case 0xB021:
			left = v
		case 0xB022:
			right = v
		case 0x9023:
			top = cfb.I16(arg, 0)
		case 0x9024:
			bottom = cfb.I16(arg, 0)
		case 0xB017:
			head = v
		case 0xB018:
			foot = v
		case 0xB025:
			gutter = v
		case 0x501C:
			start = v
		case 0x7044:
			start = cfb.U32(arg, 0)
		case 0x3011:
			restart = arg[0] != 0
		case 0x300E:
			format = int(arg[0])
		}
	})
	var b strings.Builder
	b.WriteString("<w:sectPr>")
	for k, s := range [][2]string{{"header", "even"}, {"header", "default"}, {"footer", "even"}, {"footer", "default"}, {"header", "first"}, {"footer", "first"}} {
		b.WriteString(story(s[0], s[1], k))
	}
	fmt.Fprintf(&b, `<w:type w:val="%s"/>`, [5]string{"continuous", "nextColumn", "nextPage", "evenPage", "oddPage"}[min(kind, 4)])
	turn := ""
	if wide {
		turn = ` w:orient="landscape"`
	}
	fmt.Fprintf(&b, `<w:pgSz w:w="%d" w:h="%d"%s/>`, width, height, turn)
	fmt.Fprintf(&b, `<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="%d"/>`, top, right, bottom, left, head, foot, gutter)
	numbers := map[int]string{1: "upperRoman", 2: "lowerRoman", 3: "upperLetter", 4: "lowerLetter"}[format]
	if numbers == "" {
		numbers = "decimal"
	}
	fmt.Fprintf(&b, `<w:pgNumType w:fmt="%s"`, numbers)
	if restart {
		fmt.Fprintf(&b, ` w:start="%d"`, start)
	}
	b.WriteString("/>")
	columns = min(columns, 45)
	if columns > 1 && len(widths) >= columns {
		b.WriteString(`<w:cols w:num="` + strconv.Itoa(columns) + `" w:equalWidth="0">`)
		for i := range columns {
			fmt.Fprintf(&b, `<w:col w:w="%d" w:space="%d"/>`, widths[i], gaps[i])
		}
		b.WriteString("</w:cols>")
	} else if columns > 1 {
		fmt.Fprintf(&b, `<w:cols w:num="%d" w:space="%d"/>`, columns, gap)
	}
	if first {
		b.WriteString("<w:titlePg/>")
	}
	b.WriteString("</w:sectPr>")
	return b.String()
}
