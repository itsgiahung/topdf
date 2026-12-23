package msxls

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/itsgiahung/topdf/internal/cfb"
)

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // also replaces characters XML forbids
	return b.String()
}

const (
	header    = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	sheetNS   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	relNS     = "http://schemas.openxmlformats.org/package/2006/relationships"
	docRelNS  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	xdrNS     = "http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
	drawNS    = "http://schemas.openxmlformats.org/drawingml/2006/main"
	chartNS   = "http://schemas.openxmlformats.org/drawingml/2006/chart"
	contentNS = "http://schemas.openxmlformats.org/package/2006/content-types"
)

// writer collects the files of the .xlsx.
type writer struct {
	files    map[string][]byte
	links    map[string][]link // relationships by file
	types    []string          // the content type of the parts we name
	part     string            // the file being written
	media    map[string]string // names of the pictures already kept
	pictures int
	drawings int
	charts   int
	ids      int
}

// link is one relationship of a part, to a part of the same package.
type link struct{ kind, target string }

// rel writes a further relationship of the current part and gives its number.
func (o *writer) rel(kind, target string) string {
	o.links[o.part] = append(o.links[o.part], link{kind, target})
	return fmt.Sprintf("rId%d", len(o.links[o.part]))
}

// override names the content type of a part.
func (o *writer) override(part, kind string) {
	o.types = append(o.types, `<Override PartName="/`+part+`" ContentType="`+kind+`"/>`)
}

// number writes a length of the file, in twips or in hundredths.
func number(n, per int) string {
	if n < 0 {
		return "-" + number(-n, per)
	}
	return strconv.FormatFloat(float64(n)/float64(per), 'g', 7, 64)
}

// value writes a number of a cell, as exactly as the file holds it.
func value(f float64) string {
	if f != f || f > 1e308 || f < -1e308 {
		return ""
	}
	if f == float64(int64(f)) && f < 1e15 && f > -1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func (b *book) write() ([]byte, error) {
	b.out = writer{files: map[string][]byte{}, links: map[string][]link{}, media: map[string]string{}}
	o := &b.out
	o.files["xl/styles.xml"] = b.stylesXML()
	o.override("xl/styles.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml")

	for i, s := range b.sheets {
		// A chart sheet prints the chart it holds: it becomes a worksheet with
		// the chart on it, which reads and prints the same.
		name := "xl/worksheets/sheet" + itoa(i+1) + ".xml"
		o.part = name
		drawn := b.drawings(s)
		o.files[name] = []byte(header + b.sheetXML(s, drawn))
		o.override(name, "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml")
	}
	o.files["xl/workbook.xml"] = b.workbook()
	o.files["_rels/.rels"] = []byte(header + `<Relationships xmlns="` + relNS + `">` +
		`<Relationship Id="rId1" Type="` + docRelNS + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	return o.pack()
}

func (b *book) workbook() []byte {
	var sheets strings.Builder
	var links []link
	for i, s := range b.sheets {
		state := ""
		switch s.state {
		case 1:
			state = ` state="hidden"`
		case 2:
			state = ` state="veryHidden"`
		}
		sheets.WriteString(`<sheet name="` + escape(s.name) + `" sheetId="` + itoa(i+1) +
			`" r:id="rId` + itoa(i+1) + `"` + state + `/>`)
		links = append(links, link{"worksheet", "worksheets/sheet" + itoa(i+1) + ".xml"})
	}
	links = append(links, link{"styles", "styles.xml"})
	b.out.links["xl/workbook.xml"] = links

	names := b.definedNames()
	pr := ""
	if b.date04 {
		pr = `<workbookPr date1904="1"/>`
	}
	return []byte(header + `<workbook xmlns="` + sheetNS + `" xmlns:r="` + docRelNS + `">` + pr +
		`<bookViews><workbookView activeTab="0"/></bookViews><sheets>` + sheets.String() + `</sheets>` +
		names + `<calcPr calcId="191029"/></workbook>`)
}

// definedNames gives the print areas and the rows and columns that repeat on
// every page, which a reader takes from names of this kind.
func (b *book) definedNames() string {
	var out strings.Builder
	for i, s := range b.sheets {
		for _, n := range b.names {
			b.spend(64)
			if n.scope != -1 && n.scope != s.index {
				continue
			}
			kind := strings.TrimPrefix(strings.ToLower(n.text), "_xlnm.")
			name := map[string]string{"print_area": "_xlnm.Print_Area", "print_titles": "_xlnm.Print_Titles"}[kind]
			if name == "" {
				continue
			}
			var parts []string
			for _, a := range b.readAreas(n.tokens) {
				text := a.text(b)
				if kind == "print_titles" {
					text = a.titles(b)
				}
				if text != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) == 0 {
				continue
			}
			fmt.Fprintf(&out, `<definedName name="%s" localSheetId="%d">%s</definedName>`, name, i, escape(strings.Join(parts, ",")))
		}
	}
	if out.Len() == 0 {
		return ""
	}
	return "<definedNames>" + out.String() + "</definedNames>"
}

func (o *writer) pack() ([]byte, error) {
	defaults := map[string]string{
		"rels": "application/vnd.openxmlformats-package.relationships+xml",
		"xml":  "application/xml",
		"png":  "image/png", "jpeg": "image/jpeg", "bmp": "image/bmp",
		"tiff": "image/tiff", "emf": "image/x-emf", "wmf": "image/x-wmf",
	}
	var types strings.Builder
	types.WriteString(header + `<Types xmlns="` + contentNS + `">`)
	for _, ext := range slices.Sorted(maps.Keys(defaults)) {
		types.WriteString(`<Default Extension="` + ext + `" ContentType="` + defaults[ext] + `"/>`)
	}
	types.WriteString(`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	types.WriteString(strings.Join(o.types, "") + `</Types>`)
	o.files["[Content_Types].xml"] = []byte(types.String())

	for part, links := range o.links {
		var s strings.Builder
		s.WriteString(header + `<Relationships xmlns="` + relNS + `">`)
		for i, l := range links {
			fmt.Fprintf(&s, `<Relationship Id="rId%d" Type="%s/%s" Target="%s"/>`,
				i+1, docRelNS, l.kind, l.target)
		}
		s.WriteString(`</Relationships>`)
		o.files[relsName(part)] = []byte(s.String())
	}

	total := 0
	for _, f := range o.files {
		total += len(f)
	}
	if total > maxOutput {
		return nil, cfb.ErrBroken
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(o.files)) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(o.files[name]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// relsName gives the file that holds the relationships of a part.
func relsName(part string) string {
	at := strings.LastIndexByte(part, '/')
	return part[:at+1] + "_rels/" + part[at+1:] + ".rels"
}

// sheetXML writes one sheet, with its cells and what it says of a page.
func (b *book) sheetXML(s *sheet, drawn bool) string {
	var w strings.Builder
	w.WriteString(`<worksheet xmlns="` + sheetNS + `" xmlns:r="` + docRelNS + `">`)
	if s.page.fit {
		w.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
	}
	w.WriteString(`<dimension ref="` + s.dimension() + `"/>`)
	w.WriteString(`<sheetViews><sheetView workbookViewId="0"/></sheetViews>`)
	w.WriteString(b.format(s))
	w.WriteString(s.columns())
	w.WriteString("<sheetData>")
	w.WriteString(b.rows(s))
	w.WriteString("</sheetData>")
	if len(s.merges) > 0 {
		w.WriteString(`<mergeCells count="` + itoa(len(s.merges)) + `">`)
		for _, m := range s.merges {
			if m[1] < m[0] || m[3] < m[2] {
				continue
			}
			w.WriteString(`<mergeCell ref="` + ref(m[0], m[2]) + `:` + ref(m[1], m[3]) + `"/>`)
		}
		w.WriteString(`</mergeCells>`)
	}
	w.WriteString(s.conds.xml())
	w.WriteString(s.printOptions())
	if len(s.rowBreaks) > 0 {
		w.WriteString(`<rowBreaks count="` + itoa(len(s.rowBreaks)) + `" manualBreakCount="` + itoa(len(s.rowBreaks)) + `">`)
		for _, n := range s.rowBreaks {
			w.WriteString(`<brk id="` + itoa(n) + `" min="0" max="16383" man="1"/>`)
		}
		w.WriteString(`</rowBreaks>`)
	}
	if len(s.colBreaks) > 0 {
		w.WriteString(`<colBreaks count="` + itoa(len(s.colBreaks)) + `" manualBreakCount="` + itoa(len(s.colBreaks)) + `">`)
		for _, n := range s.colBreaks {
			w.WriteString(`<brk id="` + itoa(n) + `" min="0" max="1048575" man="1"/>`)
		}
		w.WriteString(`</colBreaks>`)
	}
	if drawn {
		w.WriteString(`<drawing r:id="rId1"/>`)
	}
	w.WriteString(`</worksheet>`)
	return w.String()
}

// dimension gives the range of cells a sheet has.
func (s *sheet) dimension() string {
	if len(s.cells) == 0 {
		return "A1"
	}
	first, last := coord{1 << 30, 1 << 30}, coord{-1, -1}
	for c := range s.cells {
		first.row, first.col = min(first.row, c.row), min(first.col, c.col)
		last.row, last.col = max(last.row, c.row), max(last.col, c.col)
	}
	if first == last {
		return ref(first.row, first.col)
	}
	return ref(first.row, first.col) + ":" + ref(last.row, last.col)
}

// format writes the sizes of the rows and of the columns of a sheet.
func (b *book) format(s *sheet) string {
	height := 300
	if s.height > 0 {
		height = s.height
	}
	out := `<sheetFormatPr defaultRowHeight="` + number(height, 20) + `"`
	if s.flat {
		out += ` zeroHeight="1"`
	}
	return out + ` defaultColWidth="` + number(s.usualWidth(), 256) + `"/>`
}

// columns writes the widths of the columns, and the ones that are hidden.
func (s *sheet) columns() string {
	if len(s.cols) == 0 {
		return ""
	}
	keys := slices.Sorted(maps.Keys(s.cols))
	var w strings.Builder
	w.WriteString("<cols>")
	for _, col := range keys {
		info := s.cols[col]
		w.WriteString(`<col min="` + itoa(col+1) + `" max="` + itoa(col+1) + `"`)
		if info.width > 0 {
			w.WriteString(` width="` + number(info.width, 256) + `" customWidth="1"`)
		}
		if info.hidden {
			w.WriteString(` hidden="1"`)
		}
		if info.outline > 0 {
			w.WriteString(` outlineLevel="` + itoa(info.outline) + `"`)
		}
		if info.collapsed {
			w.WriteString(` collapsed="1"`)
		}
		w.WriteString("/>")
	}
	w.WriteString("</cols>")
	return w.String()
}

// rows writes the cells of a sheet, row by row.
func (b *book) rows(s *sheet) string {
	byRow := map[int][]coord{}
	for c := range s.cells {
		byRow[c.row] = append(byRow[c.row], c)
	}
	for row := range s.rows {
		if byRow[row] == nil {
			byRow[row] = nil
		}
	}
	var w strings.Builder
	for _, row := range slices.Sorted(maps.Keys(byRow)) {
		info, ok := s.rows[row]
		w.WriteString(`<row r="` + itoa(row+1) + `"`)
		if ok && info.height > 0 && !info.flat && (info.mismatch || s.height <= 0 || info.height != s.height) {
			w.WriteString(` ht="` + number(info.height, 20) + `" customHeight="1"`)
		}
		if info.hidden {
			w.WriteString(` hidden="1"`)
		}
		if ok && info.outline {
			w.WriteString(` outlineLevel="1"`)
		}
		if ok && info.collapsed {
			w.WriteString(` collapsed="1"`)
		}
		cells := byRow[row]
		slices.SortFunc(cells, func(a, c coord) int { return a.col - c.col })
		if len(cells) == 0 {
			w.WriteString("/>")
			continue
		}
		w.WriteString(">")
		for _, c := range cells {
			w.WriteString(b.cellXML(c, s.cells[c]))
		}
		w.WriteString("</row>")
	}
	return w.String()
}

func (b *book) cellXML(c coord, v cell) string {
	b.spend(len(v.text) + len(v.runs)*300) // many cells may show one long string
	out := `<c r="` + ref(c.row, c.col) + `"`
	if v.xf > 0 && v.xf < len(b.xfs) {
		out += ` s="` + itoa(v.xf) + `"`
	}
	switch v.kind {
	case 'n':
		n := value(v.num)
		if n == "" {
			return out + ` t="e"><v>#NUM!</v></c>`
		}
		return out + `><v>` + n + `</v></c>`
	case 's':
		if v.text == "" && len(v.runs) == 0 {
			return out + `/>`
		}
		return out + ` t="inlineStr"><is>` + b.rich(v) + `</is></c>`
	case 'b':
		n := "0"
		if v.num != 0 {
			n = "1"
		}
		return out + ` t="b"><v>` + n + `</v></c>`
	case 'e':
		return out + ` t="e"><v>` + escape(v.err) + `</v></c>`
	}
	return out + "/>"
}

// rich writes the text of a cell, in the fonts the file gives it.
func (b *book) rich(v cell) string {
	if len(v.runs) == 0 || len(v.text) > maxText {
		return `<t xml:space="preserve">` + escape(v.text) + `</t>`
	}
	chars := utf16.Encode([]rune(v.text)) // the places count these
	var w strings.Builder
	runs := v.runs
	if runs[0].at > 0 && v.xf < len(b.xfs) {
		runs = append([]run{{0, b.xfs[v.xf].font}}, runs...)
	}
	for i, r := range runs {
		from := max(r.at, 0)
		to := len(chars)
		if i+1 < len(runs) {
			to = min(runs[i+1].at, len(chars))
		}
		from = min(from, len(chars))
		if from >= to {
			continue
		}
		f := font{name: "Arial", height: 200}
		if r.font < len(b.fonts) {
			f = b.fonts[r.font]
		}
		w.WriteString("<r>" + b.fontXML(f, "rPr") + `<t xml:space="preserve">` + escape(string(utf16.Decode(chars[from:to]))) + `</t></r>`)
	}
	if w.Len() == 0 {
		return `<t xml:space="preserve">` + escape(v.text) + `</t>`
	}
	return w.String()
}

// printOptions writes how a sheet is put on paper.
func (s *sheet) printOptions() string {
	p := &s.page
	var w strings.Builder
	if p.heads || p.grid || p.centre || p.mid {
		w.WriteString("<printOptions")
		if p.heads {
			w.WriteString(` headings="1"`)
		}
		if p.grid {
			w.WriteString(` gridLines="1"`)
		}
		if p.centre {
			w.WriteString(` horizontalCentered="1"`)
		}
		if p.mid {
			w.WriteString(` verticalCentered="1"`)
		}
		w.WriteString("/>")
	}
	w.WriteString(`<pageMargins left="` + margin(p.margin[0]) + `" right="` + margin(p.margin[1]) +
		`" top="` + margin(p.margin[2]) + `" bottom="` + margin(p.margin[3]) +
		`" header="` + margin(p.margin[4]) + `" footer="` + margin(p.margin[5]) + `"/>`)
	if p.set {
		w.WriteString("<pageSetup")
		noPrinter := p.options&0x04 != 0
		noOrient := p.options&0x40 != 0
		if !noPrinter {
			if p.paper != 0 {
				w.WriteString(` paperSize="` + itoa(p.paper) + `"`)
			}
			if p.scale != 0 {
				w.WriteString(` scale="` + itoa(p.scale) + `"`)
			}
			if p.hdpi != 0 {
				w.WriteString(` horizontalDpi="` + itoa(p.hdpi) + `"`)
			}
			if p.vdpi != 0 {
				w.WriteString(` verticalDpi="` + itoa(p.vdpi) + `"`)
			}
			if p.copies != 0 {
				w.WriteString(` copies="` + itoa(p.copies) + `"`)
			}
			if !noOrient {
				if p.options&0x02 == 0 {
					w.WriteString(` orientation="landscape"`)
				} else {
					w.WriteString(` orientation="portrait"`)
				}
			}
		}
		if p.options&0x80 != 0 && p.start != 0 {
			w.WriteString(` firstPageNumber="` + itoa(p.start) + `" useFirstPageNumber="1"`)
		}
		// Zero is "as many pages as it takes", and leaving it out means one.
		w.WriteString(` fitToWidth="` + itoa(p.fitW) + `" fitToHeight="` + itoa(p.fitH) + `"`)
		if p.options&0x01 != 0 {
			w.WriteString(` pageOrder="overThenDown"`)
		}
		if p.options&0x08 != 0 {
			w.WriteString(` blackAndWhite="1"`)
		}
		if p.options&0x10 != 0 {
			w.WriteString(` draft="1"`)
		}
		if p.options&0x20 != 0 {
			if p.options&0x0200 != 0 {
				w.WriteString(` cellComments="atEnd"`)
			} else {
				w.WriteString(` cellComments="asDisplayed"`)
			}
		}
		w.WriteString(` errors="` + [4]string{"displayed", "blank", "dash", "NA"}[p.options>>10&3] + `"/>`)
	}
	if p.headT != "" || p.footT != "" {
		w.WriteString("<headerFooter>")
		if p.headT != "" {
			w.WriteString("<oddHeader>" + escape(p.headT) + "</oddHeader>")
		}
		if p.footT != "" {
			w.WriteString("<oddFooter>" + escape(p.footT) + "</oddFooter>")
		}
		w.WriteString("</headerFooter>")
	}
	return w.String()
}

// margin writes a margin of a page, which is a number of inches.
func margin(f float64) string {
	if f < 0 {
		f = 0
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}
