package odsxlsx

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/xlsxdocx"
)

// write packs the book.
func (b *book) write() ([]byte, error) {
	var names []string
	used := map[string]bool{}
	for _, s := range b.sheets {
		s.name = cleanName(s.name, used)
		names = append(names, s.name)
	}
	// The sheets come first: writing them is what fills the style lists.
	draws := make([]*drawPart, len(b.sheets))
	b.xf.xfID(&b.base) // format 0 is that of every cell that is not written
	sheets := make([]string, len(b.sheets))
	n := 0
	for i, s := range b.sheets {
		if d := b.drawing(s); d != nil {
			n++
			d.name = fmt.Sprintf("xl/drawings/drawing%d.xml", n)
			draws[i] = d
			s.hasDrawing = true
		}
		sheets[i] = b.sheetXML(s)
	}
	b.drawingCount = n
	var w pkg
	w.put("[Content_Types].xml", b.types(len(b.sheets)))
	w.put("_rels/.rels", xmlHead+`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	w.put("xl/workbook.xml", b.workbook(names))
	var rels strings.Builder
	rels.WriteString(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := range b.sheets {
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
	}
	fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, len(b.sheets)+1)
	rels.WriteString(`</Relationships>`)
	w.put("xl/_rels/workbook.xml.rels", rels.String())
	// The default cell font must be the first of styles.xml: headers use it.
	b.xf.fontID(b.base.font)
	w.put("xl/styles.xml", b.xf.styleXML())
	for i, xml := range sheets {
		w.put(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), xml)
		if d := draws[i]; d != nil {
			w.put(fmt.Sprintf("xl/worksheets/_rels/sheet%d.xml.rels", i+1), xmlHead+
				`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
				`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/drawing" Target="../drawings/`+
				d.name[len("xl/drawings/"):]+`"/></Relationships>`)
			w.put(d.name, d.xml)
			if d.rels != "" {
				w.put("xl/drawings/_rels/"+d.name[len("xl/drawings/"):]+".rels", d.rels)
			}
			for _, p := range d.parts { // charts; the pictures are below
				w.put(p.name, string(p.data))
			}
		}
	}
	if b.shapes != nil {
		for name, data := range b.shapes.Media() {
			w.put("xl/media/"+name, string(data))
		}
	}
	return w.done()
}

// pkg collects the parts of the zip.
type pkg struct {
	names  []string
	parts  map[string]string
	failed error
}

func (p *pkg) put(name, data string) {
	if p.parts == nil {
		p.parts = map[string]string{}
	}
	p.names = append(p.names, name)
	p.parts[name] = data
}

func (p *pkg) done() ([]byte, error) {
	if p.failed != nil {
		return nil, p.failed
	}
	return zipBytes(p.names, p.parts)
}

// cleanName makes a sheet name that no other sheet has.
func cleanName(name string, used map[string]bool) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < ' ' || strings.ContainsRune(`[]:*?/\`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
		if b.Len() >= 400 { // Excel takes 31 letters, but a header may print the whole name
			break
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		s = "Sheet"
	}
	base := s
	for i := 2; used[strings.ToLower(s)]; i++ {
		s = base + " " + strconv.Itoa(i)
	}
	used[strings.ToLower(s)] = true
	return s
}

func (b *book) types(n int) string {
	var t strings.Builder
	t.WriteString(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/>` +
		`<Default Extension="gif" ContentType="image/gif"/><Default Extension="bmp" ContentType="image/bmp"/>` +
		`<Default Extension="emf" ContentType="image/x-emf"/><Default Extension="wmf" ContentType="image/x-wmf"/>` +
		`<Default Extension="tiff" ContentType="image/tiff"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>`)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&t, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
	}
	for i := 1; i <= b.drawingCount; i++ {
		fmt.Fprintf(&t, `<Override PartName="/xl/drawings/drawing%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`, i)
	}
	for i := 1; i <= b.charts; i++ {
		fmt.Fprintf(&t, `<Override PartName="/xl/charts/chart%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`, i)
	}
	t.WriteString(`</Types>`)
	return t.String()
}

func (b *book) workbook(names []string) string {
	var w strings.Builder
	w.WriteString(xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	w.WriteString(`<workbookPr/><sheets>`)
	for i, s := range b.sheets {
		fmt.Fprintf(&w, `<sheet name="%s" sheetId="%d" r:id="rId%d"`, esc(names[i]), i+1, i+1)
		if s.hidden {
			w.WriteString(` state="hidden"`)
		}
		w.WriteString(`/>`)
	}
	w.WriteString(`</sheets>`)
	if names := b.definedNames(names); names != "" {
		w.WriteString(`<definedNames>` + names + `</definedNames>`)
	}
	w.WriteString(`</workbook>`)
	return w.String()
}

// definedNames writes the print areas and the repeated titles.
func (b *book) definedNames(names []string) string {
	var out strings.Builder
	for i, s := range b.sheets {
		if len(s.area) > 0 {
			var parts []string
			for _, a := range s.area {
				parts = append(parts, quoteName(names[i])+"!"+ref(a.r0, a.c0)+":"+ref(a.r1, a.c1))
			}
			fmt.Fprintf(&out, `<definedName name="_xlnm.Print_Area" localSheetId="%d">%s</definedName>`, i, esc(strings.Join(parts, ",")))
		}
		var titles []string
		for _, t := range s.titRows {
			titles = append(titles, quoteName(names[i])+"!$"+strconv.Itoa(t[0])+":$"+strconv.Itoa(t[1]))
		}
		for _, t := range s.titCols {
			titles = append(titles, quoteName(names[i])+"!$"+colName(t[0])+":$"+colName(t[1]))
		}
		if len(titles) > 0 {
			fmt.Fprintf(&out, `<definedName name="_xlnm.Print_Titles" localSheetId="%d">%s</definedName>`, i, esc(strings.Join(titles, ",")))
		}
	}
	return out.String()
}

func quoteName(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// ref names a cell.
func ref(r, c int) string { return "$" + colName(c) + "$" + strconv.Itoa(r) }

// plainRef names a cell without the dollars, as a merged range wants.
func plainRef(r, c int) string { return colName(c) + strconv.Itoa(r) }

// colName names a column: A, B, … Z, AA, …
func colName(c int) string {
	s := ""
	for c > 0 {
		c--
		s = string(rune('A'+c%26)) + s
		c /= 26
	}
	return s
}

// sheetXML writes one worksheet part.
func (b *book) sheetXML(s *sheet) string {
	var w strings.Builder
	w.WriteString(xmlHead + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	if s.setup.fit {
		w.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
	}
	fmt.Fprintf(&w, `<dimension ref="A1:%s"/>`, lastRef(s))
	w.WriteString(`<sheetViews><sheetView workbookViewId="0"/></sheetViews>`)
	fmt.Fprintf(&w, `<sheetFormatPr defaultRowHeight="%g"/>`, round2(s.defH))
	if cols := b.colsXML(s); cols != "" {
		w.WriteString(`<cols>` + cols + `</cols>`)
	}
	w.WriteString(`<sheetData>`)
	for _, r := range s.rowList() {
		b.rowXML(&w, s, r)
	}
	w.WriteString(`</sheetData>`)
	if len(s.merges) > 0 {
		fmt.Fprintf(&w, `<mergeCells count="%d">`, len(s.merges))
		for _, m := range s.merges {
			at := plainRef(m.r0, m.c0) + ":" + plainRef(m.r1, m.c1)
			fmt.Fprintf(&w, `<mergeCell ref="%s"/>`, at)
		}
		w.WriteString(`</mergeCells>`)
	}
	b.condsXML(&w, s)
	b.printXML(&w, s)
	if s.hasDrawing {
		w.WriteString(`<drawing r:id="rId1"/>`)
	}
	w.WriteString(`</worksheet>`)
	return w.String()
}

func round2(v float64) float64 { return float64(int(v*100+.5)) / 100 }

func lastRef(s *sheet) string {
	if s.maxRow < 1 || s.maxCol < 1 {
		return "A1"
	}
	return colName(s.maxCol) + strconv.Itoa(s.maxRow)
}

// rowList gives the row numbers that show anything, in order.
func (s *sheet) rowList() []int {
	seen := map[int]bool{}
	for r := range s.rows {
		seen[r] = true
	}
	out := make([]int, 0, len(seen))
	for r := range seen {
		out = append(out, r)
	}
	sort.Ints(out)
	return out
}

// colsXML writes the <col> records, only over the columns that matter. They name
// no style: every cell that shows something is written itself, and a style of the
// column would also paint the cells that the file gives another look.
func (b *book) colsXML(s *sheet) string {
	var w strings.Builder
	for _, c := range s.cols {
		to := min(c.to, max(s.maxCol, c.from))
		if to < c.from {
			continue
		}
		fmt.Fprintf(&w, `<col min="%d" max="%d"`, c.from, to)
		if c.width > 0 {
			fmt.Fprintf(&w, ` width="%.4f" customWidth="1"`, xlsxdocx.Chars(c.width, b.base.font.name, [4]string{"", "roman", "swiss", "modern"}[b.base.font.family], b.base.font.size))
		}
		if c.hidden {
			w.WriteString(` hidden="1"`)
		}
		w.WriteString(`/>`)
	}
	return w.String()
}

// rowXML writes one row and its cells.
func (b *book) rowXML(w *strings.Builder, s *sheet, r int) {
	info := s.rows[r]
	fmt.Fprintf(w, `<row r="%d"`, r)
	if info != nil {
		if info.height > 0 {
			fmt.Fprintf(w, ` ht="%g" customHeight="1"`, round2(info.height))
		}
		if info.hidden {
			w.WriteString(` hidden="1"`)
		}
		if info.style != "" {
			fmt.Fprintf(w, ` s="%d"`, b.xf.xfID(b.cellProps(info.style)))
		}
	}
	w.WriteString(`>`)
	cols := make([]int, 0, len(s.cells[r]))
	for c := range s.cells[r] {
		cols = append(cols, c)
	}
	sort.Ints(cols)
	for _, c := range cols {
		b.cellXML(w, s.cells[r][c], r, c)
	}
	w.WriteString(`</row>`)
}

// cellXML writes one cell.
func (b *book) cellXML(w *strings.Builder, cd *cellData, r, c int) {
	p := *b.cellProps(cd.style)
	if cd.fmt != "" {
		p.num = cd.fmt
	}
	// General turns to 1.2E+11 past eleven digits, which OpenDocument does not.
	if cd.t == 'n' && (p.num == "" || p.num == "General") && cd.num == math.Trunc(cd.num) && math.Abs(cd.num) >= 1e11 && math.Abs(cd.num) < 1e15 {
		p.num = "0"
	}
	fmt.Fprintf(w, `<c r="%s" s="%d"`, colName(c)+strconv.Itoa(r), b.xf.xfID(&p))
	switch cd.t {
	case 'n':
		fmt.Fprintf(w, `><v>%s</v></c>`, number(cd.num))
	case 'b':
		fmt.Fprintf(w, ` t="b"><v>%d</v></c>`, int(cd.num))
	case 'e':
		fmt.Fprintf(w, ` t="e"><v>%s</v></c>`, esc(textOf(cd.runs)))
	case 't':
		w.WriteString(` t="inlineStr"><is>`)
		w.WriteString(runsXML(cd.runs))
		w.WriteString(`</is></c>`)
	default:
		w.WriteString(`/>`)
	}
}

// runsXML writes the text of a cell, plain or in pieces.
func runsXML(runs []runT) string {
	own := false
	for _, r := range runs {
		if r.own {
			own = true
		}
	}
	if !own {
		return `<t xml:space="preserve">` + esc(textOf(runs)) + `</t>`
	}
	var out strings.Builder
	for _, r := range runs {
		if r.text == "" {
			continue
		}
		out.WriteString(`<r>` + runPrXML(r.font) + `<t xml:space="preserve">` + esc(r.text) + `</t></r>`)
	}
	return out.String()
}

// runPrXML writes the look of a run; what it does not name it does not have.
func runPrXML(f fontRec) string {
	x := strings.NewReplacer(`<font>`, `<rPr>`, `</font>`, `</rPr>`, `<name val=`, `<rFont val=`)
	return x.Replace(fontXML(f))
}

// number writes a number without an exponent, which the reader cannot read.
func number(v float64) string {
	if v != v || v > 1e308 || v < -1e308 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// printXML writes the printing settings of a sheet.
func (b *book) printXML(w *strings.Builder, s *sheet) {
	p := s.setup
	if p.grid || p.heads || p.hCenter || p.vCenter {
		w.WriteString(`<printOptions`)
		if p.grid {
			w.WriteString(` gridLines="1"`)
		}
		if p.heads {
			w.WriteString(` headings="1"`)
		}
		if p.hCenter {
			w.WriteString(` horizontalCentered="1"`)
		}
		if p.vCenter {
			w.WriteString(` verticalCentered="1"`)
		}
		w.WriteString(`/>`)
	}
	fmt.Fprintf(w, `<pageMargins left="%g" right="%g" top="%g" bottom="%g" header="%g" footer="%g"/>`,
		round2(p.margins[0]), round2(p.margins[1]), round2(p.margins[2]), round2(p.margins[3]), round2(p.header), round2(p.footer))
	orient := "portrait"
	if p.land {
		orient = "landscape"
	}
	fmt.Fprintf(w, `<pageSetup paperSize="%d" orientation="%s"`, p.paper, orient)
	if p.fit {
		fmt.Fprintf(w, ` fitToWidth="%d" fitToHeight="%d"`, p.fitW, p.fitH)
	} else {
		fmt.Fprintf(w, ` scale="%d"`, p.scale)
	}
	if p.order != "" {
		fmt.Fprintf(w, ` pageOrder="%s"`, p.order)
	}
	if p.first > 0 {
		fmt.Fprintf(w, ` firstPageNumber="%d" useFirstPageNumber="1"`, p.first)
	}
	w.WriteString(`/>`)
	b.hfXML(w, s)
	if len(s.rowBrk) > 0 {
		fmt.Fprintf(w, `<rowBreaks count="%d" manualBreakCount="%d">`, len(s.rowBrk), len(s.rowBrk))
		for _, id := range s.rowBrk {
			fmt.Fprintf(w, `<brk id="%d" max="16383" man="1"/>`, id)
		}
		w.WriteString(`</rowBreaks>`)
	}
	if len(s.colBrk) > 0 {
		fmt.Fprintf(w, `<colBreaks count="%d" manualBreakCount="%d">`, len(s.colBrk), len(s.colBrk))
		for _, id := range s.colBrk {
			fmt.Fprintf(w, `<brk id="%d" max="1048575" man="1"/>`, id)
		}
		w.WriteString(`</colBreaks>`)
	}
}

// hfXML writes the headers and footers of a sheet.
func (b *book) hfXML(w *strings.Builder, s *sheet) {
	h := s.hf
	if h.oddH == "" && h.oddF == "" && !h.even && !h.first {
		return
	}
	w.WriteString(`<headerFooter`)
	if h.even {
		w.WriteString(` differentOddEven="1"`)
	}
	if h.first {
		w.WriteString(` differentFirst="1"`)
	}
	w.WriteString(`>`)
	for _, k := range [][2]string{{"oddHeader", h.oddH}, {"oddFooter", h.oddF}, {"evenHeader", h.evenH},
		{"evenFooter", h.evenF}, {"firstHeader", h.firstH}, {"firstFooter", h.firstF}} {
		if k[1] != "" {
			fmt.Fprintf(w, `<%s>%s</%s>`, k[0], esc(k[1]), k[0])
		}
	}
	w.WriteString(`</headerFooter>`)
}
