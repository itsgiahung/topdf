package msdoc

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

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

type block struct {
	from, to int // without the mark at the end
	mark     rune
	look     *para
	depth    int
}

// blocks writes the paragraphs and tables between two characters.
func (d *doc) blocks(from, to int) string {
	from, to = max(from, 0), min(to, len(d.text))
	d.spend(max(0, to-from) * 8)
	if d.out.nested > 4 {
		return "<w:p/>"
	}
	d.out.nested++
	defer func() { d.out.nested-- }()
	var list []block
	for start, at := from, from; at < to; at++ {
		r := d.text[at]
		if r != '\r' && r != 7 && !(r == 12 && at == to-1) && at != to-1 {
			continue
		}
		b := block{from: start, to: at, mark: r, look: &d.paras[d.paraIndex(at)].look}
		if at == to-1 && r != '\r' && r != 7 && r != 12 {
			b.to = to
		}
		if b.look.inTable {
			b.depth = min(max(1, b.look.depth), 8)
		}
		list = append(list, b)
		start = at + 1
	}
	if out := d.group(list, 0); out != "" {
		return out
	}
	return "<w:p/>"
}

func (d *doc) group(list []block, depth int) string {
	var b strings.Builder
	for i := 0; i < len(list); {
		if list[i].depth <= depth {
			p := list[i]
			mark := d.runs[d.runIndex(min(p.to, len(d.text)-1))].look
			look := *p.look
			if look.tight { // no space between paragraphs of one style
				same := func(j int) bool { return j >= 0 && j < len(list) && list[j].look.style == look.style }
				if same(i - 1) {
					look.before, look.autoBefore = 0, false
				}
				if same(i + 1) {
					look.after, look.autoAfter = 0, false
				}
			}
			b.WriteString("<w:p>" + look.xml(d, mark.xml(d)) + d.words(p.from, p.to) + "</w:p>")
			i++
			continue
		}
		end := i
		for end < len(list) && list[end].depth > depth {
			end++
		}
		b.WriteString(d.tableXML(list[i:end], depth+1))
		i = end
	}
	return b.String()
}

func (d *doc) tableXML(list []block, depth int) string {
	type tableRow struct {
		row
		contents [][]block
	}
	var rows []tableRow
	var cells [][]block
	start := 0
	for i, p := range list {
		if p.depth != depth {
			continue
		}
		rowEnd, cellEnd := p.look.rowEnd, p.mark == 7
		if depth > 1 {
			rowEnd, cellEnd = p.look.innerRowEnd, p.look.cellEnd
		}
		switch {
		case rowEnd:
			r := tableRow{readRow(p.look.row), cells}
			if len(r.cells) > 0 {
				rows = append(rows, r)
			}
			cells, start = nil, i+1
		case cellEnd:
			cells = append(cells, list[start:i+1])
			start = i + 1
		}
	}
	if len(rows) == 0 { // not a table after all: keep the text
		flat := slices.Clone(list)
		for i := range flat {
			flat[i].depth = depth - 1
		}
		return d.group(flat, depth-1)
	}

	// Edges that differ by less than half a millimetre are one edge.
	var grid []int
	for _, r := range rows {
		grid = append(grid, r.edges...)
	}
	slices.Sort(grid)
	grid = slices.CompactFunc(grid, func(a, b int) bool { return max(a-b, b-a) < 28 })
	column := func(edge int) int {
		n, _ := slices.BinarySearch(grid, edge+1)
		return max(0, n-1)
	}

	var b strings.Builder
	first := rows[0]
	b.WriteString("<w:tbl><w:tblPr>")
	if w := first.where; first.floating {
		fmt.Fprintf(&b, `<w:tblpPr w:leftFromText="%d" w:rightFromText="%d" w:topFromText="%d" w:bottomFromText="%d"%s/>`, w.left, w.right, w.top, w.bottom, w.xml())
	}
	fmt.Fprintf(&b, `<w:tblW w:w="%d" w:type="dxa"/>`, grid[len(grid)-1]-grid[0])
	if first.align == 1 || first.align == 2 {
		fmt.Fprintf(&b, `<w:jc w:val="%s"/>`, [...]string{"", "center", "right"}[first.align])
	}
	pad := func(side string) int {
		if v, ok := first.pad[side]; ok {
			return v
		}
		if side == "left" || side == "right" {
			return max(first.gap, 0)
		}
		return 0
	}
	fmt.Fprintf(&b, `<w:tblInd w:w="%d" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblCellMar>`, grid[0])
	for _, side := range boxSides {
		fmt.Fprintf(&b, `<w:%s w:w="%d" w:type="dxa"/>`, side, pad(side))
	}
	b.WriteString("</w:tblCellMar></w:tblPr><w:tblGrid>")
	for i := 1; i < len(grid); i++ {
		fmt.Fprintf(&b, `<w:gridCol w:w="%d"/>`, grid[i]-grid[i-1])
	}
	b.WriteString("</w:tblGrid>")
	for n, r := range rows {
		b.WriteString("<w:tr><w:trPr>")
		if before := column(r.edges[0]); before > 0 {
			fmt.Fprintf(&b, `<w:gridBefore w:val="%d"/><w:wBefore w:w="%d" w:type="dxa"/>`, before, r.edges[0]-grid[0])
		}
		if r.noCut {
			b.WriteString("<w:cantSplit/>")
		}
		if r.height != 0 {
			fmt.Fprintf(&b, `<w:trHeight w:val="%d" w:hRule="%s"/>`, max(r.height, -r.height), map[bool]string{true: "exact", false: "atLeast"}[r.height < 0])
		}
		if r.header {
			b.WriteString("<w:tblHeader/>")
		}
		b.WriteString("</w:trPr>")
		for i := 0; i < len(r.cells); i++ {
			c, end := r.cells[i], i+1
			for end < len(r.cells) && r.cells[end].flags&2 != 0 {
				end++
			}
			span := column(r.edges[end]) - column(r.edges[i])
			if span < 1 && !(i == 0 && end == len(r.cells)) {
				i = end - 1
				continue
			}
			fmt.Fprintf(&b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:gridSpan w:val="%d"/>`, r.edges[end]-r.edges[i], max(span, 1))
			if c.rowsMerged&2 != 0 {
				b.WriteString(`<w:vMerge w:val="restart"/>`)
			} else if c.rowsMerged == 1 {
				b.WriteString(`<w:vMerge/>`)
			}
			lines := map[string]string{}
			for _, side := range boxSides {
				from := side
				if side == "top" && n > 0 || side == "bottom" && n < len(rows)-1 {
					from = "insideH"
				}
				if side == "left" && i > 0 || side == "right" && end < len(r.cells) {
					from = "insideV"
				}
				lines[side] = r.lines[from]
				if own := c.lines[side]; own != "" {
					lines[side] = own
				}
			}
			b.WriteString(bordersXML("tcBorders", boxSides, lines))
			if c.back != "" {
				fmt.Fprintf(&b, `<w:shd w:val="clear" w:color="auto" w:fill="%s"/>`, c.back)
			}
			if len(c.pad) > 0 {
				b.WriteString("<w:tcMar>")
				for _, side := range boxSides {
					if v, ok := c.pad[side]; ok {
						fmt.Fprintf(&b, `<w:%s w:w="%d" w:type="dxa"/>`, side, v)
					}
				}
				b.WriteString("</w:tcMar>")
			}
			// The flow of TC80: vertical, read upwards, letters turned.
			if flow := c.flags >> 2 & 7; flow&1 != 0 {
				turn := "tbRl"
				if flow&2 != 0 {
					turn = "btLr"
				}
				b.WriteString(`<w:textDirection w:val="` + turn + `"/>`)
			}
			if c.valign == 1 || c.valign == 2 {
				fmt.Fprintf(&b, `<w:vAlign w:val="%s"/>`, [...]string{"", "center", "bottom"}[c.valign])
			}
			b.WriteString("</w:tcPr>")
			content := ""
			if i < len(r.contents) {
				content = d.group(r.contents[i], depth)
			}
			if !strings.HasSuffix(content, "</w:p>") {
				content += "<w:p/>"
			}
			b.WriteString(content + "</w:tc>")
			i = end - 1
		}
		b.WriteString("</w:tr>")
	}
	b.WriteString("</w:tbl>")
	return b.String()
}

// words writes the text of one paragraph.
func (d *doc) words(from, to int) string {
	o := &d.out
	var b strings.Builder
	for i := d.runIndex(from); from < to; i++ {
		end := to
		if i+1 < len(d.runs) {
			end = min(end, d.runs[i+1].from)
		}
		if end <= from {
			continue
		}
		look := d.runs[i].look
		open := "<w:r>" + look.xml(d)
		var text strings.Builder
		flush := func() {
			if text.Len() > 0 {
				b.WriteString(open + `<w:t xml:space="preserve">` + escape(text.String()) + "</w:t></w:r>")
				text.Reset()
			}
		}
		put := func(xml string) {
			flush()
			if xml != "" {
				b.WriteString(open + xml + "</w:r>")
			}
		}
		for ; from < end; from++ {
			r := d.text[from]
			switch r {
			case 0x13:
				f := field{instruction: true}
				code := ""
				for at := from + 1; at < min(from+200, len(d.text)) && d.text[at] > 0x15; at++ {
					code += string(d.text[at])
				}
				if words := strings.Fields(code); len(words) > 0 && !d.hidden() {
					name := strings.ToUpper(words[0])
					box := ""
					if name == "FORMCHECKBOX" {
						box = d.checkBox(from+1, from+200)
					}
					if f.shown = name == "PAGE" || name == "NUMPAGES" || box != ""; f.shown {
						put(`<w:fldChar w:fldCharType="begin">` + box + `</w:fldChar>`)
						put(`<w:instrText xml:space="preserve"> ` + name + ` </w:instrText>`)
						put(`<w:fldChar w:fldCharType="separate"/>`)
					}
				}
				o.fields = append(o.fields, f)
				continue
			case 0x14:
				if n := len(o.fields); n > 0 {
					o.fields[n-1].instruction = false
				}
				continue
			case 0x15:
				if n := len(o.fields); n > 0 {
					f := o.fields[n-1]
					o.fields = o.fields[:n-1]
					if f.shown {
						put(`<w:fldChar w:fldCharType="end"/>`)
					}
				}
				continue
			}
			if d.hidden() {
				continue
			}
			if look.symbol != "" && (look.special || r == '(') {
				put(look.symbol)
				continue
			}
			switch {
			case r == '\t':
				put("<w:tab/>")
			case r == 0x0B:
				put("<w:br/>")
			case r == 0x0C:
				put(`<w:br w:type="page"/>`)
			case r == 0x0E:
				put(`<w:br w:type="column"/>`)
			case r == 0x1E:
				put("<w:noBreakHyphen/>")
			case r == 0x1F:
				put("<w:softHyphen/>")
			case r == 1 && look.special && !look.data && !look.object:
				data, kind, width, height, cut := d.inline(look.picture)
				put(o.drawing(o.picture(data, kind, width, height, cut), width, height))
			case r == 8 && look.special:
				if a, ok := o.anchors[from]; ok {
					put(d.floating(a))
				}
			case r == 2 && look.special:
				if o.part == "footnotes" || o.part == "endnotes" {
					put("<w:" + strings.TrimSuffix(o.part, "s") + "Ref/>")
				} else {
					put(o.notes[from])
				}
			case r < 0x20: // the other marks print nothing
			case r >= 0xF020 && r <= 0xF0FF:
				put(fmt.Sprintf(`<w:sym w:font="%s" w:char="%04X"/>`, escape(d.fontName(look.font)), r))
			case utf16.IsSurrogate(r):
				if from+1 < end {
					text.WriteRune(utf16.DecodeRune(r, d.text[from+1]))
					from++
				}
			default:
				text.WriteRune(r)
			}
		}
		flush()
	}
	return b.String()
}

// checkBox reads the state of a check box of a form, which the file keeps in
// the data of a mark within the field's instruction.
func (d *doc) checkBox(from, to int) string {
	for at := from; at < min(to, len(d.text)) && d.text[at] != 0x14 && d.text[at] != 0x15; at++ {
		look := d.runs[d.runIndex(at)].look
		if d.text[at] != 1 || !look.data {
			continue
		}
		b := cfb.Cut(d.data, look.picture, cfb.U32(d.data, look.picture))
		b = b[min(cfb.U16(b, 4), len(b)):]
		bits := cfb.U16(b, 4)
		name := cfb.U16(b, 10)
		if uint32(cfb.U32(b, 0)) != 0xFFFFFFFF || bits&3 != 1 {
			break
		}
		state := bits >> 2 & 31
		if state == 25 { // never ticked or cleared: as it starts
			state = cfb.U16(b, 14+name*2)
		}
		size := "<w:sizeAuto/>"
		if bits>>10&1 != 0 {
			size = fmt.Sprintf(`<w:size w:val="%d"/>`, cfb.U16(b, 8))
		}
		return fmt.Sprintf(`<w:ffData><w:checkBox>%s<w:checked w:val="%d"/></w:checkBox></w:ffData>`, size, state&1)
	}
	return ""
}

func (d *doc) hidden() bool {
	return slices.ContainsFunc(d.out.fields, func(f field) bool { return f.instruction })
}

// picture keeps a picture and gives the graphic that shows it.
func (o *writer) picture(data []byte, kind string, width, height int, cut crop) string {
	pic := o.pic(data, kind, [4]int{0, 0, width * twip, height * twip}, cut)
	if pic == "" {
		return ""
	}
	return `<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">` + pic + `</a:graphicData></a:graphic>`
}

// pic shows a picture at a place: left, top, width and height.
func (o *writer) pic(data []byte, kind string, at [4]int, cut crop) string {
	if data == nil {
		return ""
	}
	name := o.media[string(data)]
	if name == "" {
		name = fmt.Sprintf("media/image%d.%s", len(o.media)+1, kind)
		o.media[string(data)] = name
		o.files["word/"+name] = data
	}
	return fmt.Sprintf(`<pic:pic><pic:nvPicPr><pic:cNvPr id="0" name=""/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/>%s<a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic>`,
		o.link("image", name), cut.xml(), at[0], at[1], at[2], at[3])
}

var (
	dashes = [11]string{"", "sysDash", "sysDot", "sysDashDot", "sysDashDotDot", "dot", "dash", "lgDash", "dashDot", "lgDashDot", "lgDashDotDot"}
	heads  = [6]string{"", "triangle", "stealth", "diamond", "oval", "arrow"}
)

// graphic draws a floating picture, a shape or a group at a place: left, top,
// width and height. It gives "" for what cannot be drawn.
func (d *doc) graphic(id int, s shape, at [4]int, depth int) string {
	o := &d.out
	d.spend(64)
	if s.picture > 0 && s.picture <= len(o.store) {
		data, kind := odraw.Stored(o.store[s.picture-1], d.main)
		d.spend(len(data) / 2)
		if pic := o.pic(data, kind, at, s.cut); pic != "" {
			return pic
		}
	}
	if len(s.parts) > 0 {
		name := "wpg:grpSp"
		if depth == 0 {
			name = "wpg:wgp"
		}
		// The places in a group are in units of its own, too coarse to pass on.
		scale := func(v, side int) int {
			return int(int64(v) * int64(at[side+2]) / int64(max(s.units[side+2]-s.units[side], 1)))
		}
		var inner strings.Builder
		for _, p := range s.parts {
			box := p.shape.place
			inner.WriteString(d.graphic(p.id, p.shape, [4]int{at[0] + scale(box[0]-s.units[0], 0), at[1] + scale(box[1]-s.units[1], 1),
				scale(box[2]-box[0], 0), scale(box[3]-box[1], 1)}, depth+1))
		}
		place := fmt.Sprintf(`x="%d" y="%d"/><a:%%s cx="%d" cy="%d"/>`, at[0], at[1], at[2], at[3])
		return `<` + name + `><wpg:cNvGrpSpPr/><wpg:grpSpPr><a:xfrm><a:off ` + fmt.Sprintf(place, "ext") + `<a:chOff ` + fmt.Sprintf(place, "chExt") +
			`</a:xfrm></wpg:grpSpPr>` + inner.String() + `</` + name + `>`
	}
	body, isBox := "", false
	if at, found := o.boxes[id]; found && s.hasText {
		delete(o.boxes, id) // shown once, even when it holds itself
		fields := o.fields
		o.fields = nil
		body, isBox = `<wps:txbx><w:txbxContent>`+d.blocks(at[0], at[1]-1)+`</w:txbxContent></wps:txbx>`, true
		o.fields = fields
	}
	preset := odraw.Presets[s.kind]
	if s.kind >= 136 && s.kind <= 175 { // letters drawn as a shape
		preset = ""
	}
	if s.kind == 202 || preset == "" && isBox {
		preset = "rect"
	}
	if preset == "" && s.path == nil {
		return ""
	}
	line := s.kind == 20 || s.kind >= 32 && s.kind <= 40
	fill := "<a:noFill/>"
	if s.fill != "" && s.kind != 19 && !line {
		fill = `<a:solidFill><a:srgbClr val="` + s.fill + `"/></a:solidFill>`
	}
	stroke := "<a:noFill/>"
	if s.line != "" {
		stroke = `<a:solidFill><a:srgbClr val="` + s.line + `"/></a:solidFill>`
		if s.dash > 0 && s.dash < len(dashes) {
			stroke += `<a:prstDash val="` + dashes[s.dash] + `"/>`
		}
		for i, end := range s.ends {
			if end > 0 && end < len(heads) {
				stroke += `<a:` + [2]string{"head", "tail"}[i] + `End type="` + heads[end] + `"/>`
			}
		}
	}
	outline := `<a:prstGeom prst="` + preset + `"><a:avLst/></a:prstGeom>`
	if s.path != nil {
		d.spend(len(s.path.Steps))
		outline = s.path.XML(s.fill != "")
	}
	turned := ""
	if !isBox {
		if s.turn != 0 {
			turned += fmt.Sprintf(` rot="%d"`, s.turn)
		}
		if s.flags&0x40 != 0 {
			turned += ` flipH="1"`
		}
		if s.flags&0x80 != 0 {
			turned += ` flipV="1"`
		}
		// Near a quarter turn the file keeps the box as it looks.
		if quarter := s.turn % 10800000; quarter >= 2700000 && quarter < 8100000 {
			at = [4]int{at[0] + (at[2]-at[3])/2, at[1] + (at[3]-at[2])/2, at[3], at[2]}
		}
	}
	return fmt.Sprintf(`<wps:wsp><wps:cNvSpPr/><wps:spPr><a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>%s%s<a:ln w="%d">%s</a:ln></wps:spPr>%s<wps:bodyPr%s/></wps:wsp>`,
		turned, at[0], at[1], at[2], at[3], outline, fill, cmp.Or(s.width, 9525), stroke, body, strings.Join(s.insets[:], ""))
}

func (o *writer) drawing(graphic string, width, height int) string {
	if graphic == "" || width <= 0 || height <= 0 {
		return ""
	}
	o.id++
	return fmt.Sprintf(`<w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name=""/>%s</wp:inline></w:drawing>`,
		width*twip, height*twip, o.id, graphic)
}

func (d *doc) floating(a anchor) string {
	o := &d.out
	s, ok := o.shapes[a.id]
	width, height := a.right-a.left, a.bottom-a.top
	if !ok || width < 0 || height < 0 {
		return ""
	}
	// Held to its character across and to its line down, at no distance, is how
	// a drawing that stands in the text like a letter is kept: it takes room.
	inline := s.relH == 4 && s.relV == 4 && a.left == 0 && a.top == 0
	uri := "http://schemas.microsoft.com/office/word/2010/wordprocessingShape"
	graphic := d.graphic(a.id, s, [4]int{0, 0, width * twip, height * twip}, 0)
	switch {
	case s.picture > 0 && strings.HasPrefix(graphic, "<pic"):
		uri = "http://schemas.openxmlformats.org/drawingml/2006/picture"
	case len(s.parts) > 0:
		uri = "http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"
	case graphic == "" && inline: // not drawn, but its room is kept
		graphic = d.graphic(a.id, shape{kind: 1}, [4]int{0, 0, width * twip, height * twip}, 0)
	}
	if graphic == "" {
		return ""
	}
	graphic = `<a:graphic><a:graphicData uri="` + uri + `">` + graphic + `</a:graphicData></a:graphic>`
	width, height = max(width, 1), max(height, 1)
	if inline {
		return o.drawing(graphic, width, height)
	}
	o.id++
	behind := a.flags >> 14 & 1
	wrap := map[int]string{0: `<wp:wrapSquare wrapText="bothSides"/>`, 1: "<wp:wrapTopAndBottom/>", 3: "<wp:wrapNone/>"}[a.flags>>5&15]
	if wrap == "" {
		wrap = `<wp:wrapSquare wrapText="bothSides"/>`
	}
	// position counts from what the anchor names unless the shape says more.
	position := func(rel, align, offset int, from []string, names []string) string {
		at := from[0]
		if rel > 0 && rel <= len(from[1:]) {
			at = from[rel]
		}
		if align > 1 && align-2 < len(names) {
			return fmt.Sprintf(`relativeFrom="%s"><wp:align>%s</wp:align>`, at, names[align-2])
		}
		return fmt.Sprintf(`relativeFrom="%s"><wp:posOffset>%d</wp:posOffset>`, at, offset*twip)
	}
	across := position(s.relH, s.alignH, a.left,
		[]string{[4]string{"margin", "page", "column", "column"}[a.flags>>1&3], "margin", "page", "column", "character"},
		[]string{"left", "center", "right", "inside", "outside"})
	down := position(s.relV, s.alignV, a.top,
		[]string{[4]string{"margin", "page", "paragraph", "paragraph"}[a.flags>>3&3], "margin", "page", "paragraph", "line"},
		[]string{"top", "center", "bottom", "inside", "outside"})
	return fmt.Sprintf(`<w:drawing><wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="%d" behindDoc="%d" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/>`+
		`<wp:positionH %s</wp:positionH><wp:positionV %s</wp:positionV>`+
		`<wp:extent cx="%d" cy="%d"/>%s<wp:docPr id="%d" name=""/>%s</wp:anchor></w:drawing>`,
		s.order, behind, across, down, width*twip, height*twip, wrap, o.id, graphic)
}
