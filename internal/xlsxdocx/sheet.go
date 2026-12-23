package xlsxdocx

import (
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// rect is a range of cells, both ends included.
type rect struct{ r0, c0, r1, c1 int }

func (a rect) has(r, c int) bool { return r >= a.r0 && r <= a.r1 && c >= a.c0 && c <= a.c1 }

type cell struct {
	col   int
	kind  byte // 'n' number, 'b' boolean, 'e' error, 't' text, 0 nothing
	num   float64
	runs  []run // of a text or an error
	style int
}

type row struct {
	n      int
	height float64 // points; 0 when hidden
	style  int     // -1: none
	cells  []cell  // by column
	merges []rect  // that touch this row
	spills []spill
}

// spill is text wider than its cell that runs on over empty neighbours.
type spill struct {
	at       int // column of the cell
	from, to int // columns it shows in
}

type setup struct {
	paper               [2]float64 // points, upright
	landscape           bool
	margin              [6]float64 // left right top bottom header footer, points
	scale               float64    // 0: fit to the pages below
	fitWide, fitTall    int        // 0: as many as needed
	across              bool       // the next page is to the right
	grid, headings      bool
	middleH, middleV    bool
	firstPage           int          // 0: go on counting
	hf                  [3][2]string // odd, even, first; header, footer
	evenHF, firstHF     bool
	fixedHF             bool         // headers keep their size when the sheet is scaled
	rowBreaks, colBreak map[int]bool // a page ends after these
}

type sheet struct {
	setup
	b         *book
	name      string
	chart     bool // a chart sheet: one page without cells
	rows      map[int]*row
	order     []int     // numbers of rows that the file tells about
	extra     []float64 // for order: how far heights before it differ from the usual one
	rowHeight float64   // of rows that the file does not tell about
	colX      []float64 // left edge of column i in points; [1] is 0
	colStyle  []int32   // by column, -1: none
	merges    []rect
	areas     []rect
	titleRows [2]int // 0, 0: none
	titleCols [2]int
	headPics  map[string]headPic // by place, such as LH or CFFIRST
	conds     []*condRule
	tables    []table
	drawings  []drawing
	rels      map[string]ooxml.Rel // of the drawing part
	open      map[[2]int]string    // formulas, by row and column, that are not worked out yet
	deep      int                  // how many formulas wait for one another
}

func usualSetup() setup {
	return setup{paper: papers[9], margin: [6]float64{50.4, 50.4, 54, 54, 21.6, 21.6}, scale: 1, fitWide: 1, fitTall: 1,
		rowBreaks: map[int]bool{}, colBreak: map[int]bool{}}
}

// papers are the usual sizes in points, by the number of pageSetup.
var papers = map[int64][2]float64{
	1: {612, 792}, 2: {612, 792}, 3: {792, 1224}, 4: {1224, 792}, 5: {612, 1008}, 6: {396, 612}, 7: {522, 756},
	8: {841.9, 1190.6}, 9: {595.3, 841.9}, 10: {595.3, 841.9}, 11: {419.5, 595.3}, 12: {708.7, 1000.6}, 13: {515.9, 728.5},
	14: {612, 936}, 20: {297, 684}, 27: {311.8, 623.6}, 28: {459.2, 649.1}, 30: {649.1, 918.4}, 31: {323.1, 459.2}, 34: {498.9, 708.7},
}

func (b *book) readSheet(rel ooxml.Rel, area, titles string) (*sheet, error) {
	root, err := b.f.XML(rel.Target)
	if err != nil || root == nil {
		return nil, err
	}
	rels, err := b.f.Rels(rel.Target)
	if err != nil {
		return nil, err
	}
	s := &sheet{b: b, setup: usualSetup(), chart: rel.Type == "chartsheet", rows: map[int]*row{}, areas: rects(area)}
	for _, t := range rects(titles) {
		if t.c1-t.c0 == maxCol-1 {
			s.titleRows = [2]int{t.r0, t.r1}
		} else {
			s.titleCols = [2]int{t.c0, t.c1}
		}
	}
	s.readSetup(root)
	s.readCols(root)
	s.readRows(root)
	s.calculate()
	s.readMerges(root)
	s.readConds(root)
	for _, p := range root.Kid("tableParts").All("tablePart") {
		s.readTable(rels[p.RID("id")].Target)
	}
	s.measure()
	if err := s.readHeadPics(rels[root.Kid("legacyDrawingHF").RID("id")].Target); err != nil {
		return nil, err
	}
	if err := s.readObjects(rels[root.Kid("legacyDrawing").RID("id")].Target); err != nil {
		return nil, err
	}
	return s, s.readDrawings(rels[root.Kid("drawing").RID("id")].Target)
}

func (s *sheet) readSetup(root *ooxml.Node) {
	p := root.Kid("pageSetup")
	if size, ok := papers[p.Int("paperSize", 9)]; ok {
		s.paper = size
	}
	s.landscape = p.Attr("orientation") == "landscape" || s.chart && p.Attr("orientation") != "portrait"
	m := root.Kid("pageMargins")
	for i, name := range [6]string{"left", "right", "top", "bottom", "header", "footer"} {
		if v, ok := parseNum(m.Attr(name)); ok && v >= 0 && v < 20 {
			s.margin[i] = v * 72
		}
	}
	if v := p.Int("scale", 100); v >= 10 && v <= 400 {
		s.scale = float64(v) / 100
	}
	if root.Kid("sheetPr", "pageSetUpPr").Bool("fitToPage", false) {
		s.scale = 0
		s.fitWide, s.fitTall = int(max(0, p.Int("fitToWidth", 1))), int(max(0, p.Int("fitToHeight", 1)))
	}
	s.across = p.Attr("pageOrder") == "overThenDown"
	if p.Bool("useFirstPageNumber", false) {
		s.firstPage = int(p.Int("firstPageNumber", 0))
	}
	o := root.Kid("printOptions")
	s.grid, s.headings = o.Bool("gridLines", false), o.Bool("headings", false)
	s.middleH, s.middleV = o.Bool("horizontalCentered", false), o.Bool("verticalCentered", false)
	hf := root.Kid("headerFooter")
	for i, kind := range [3]string{"odd", "even", "first"} {
		for j, end := range [2]string{"Header", "Footer"} {
			if n := hf.Kid(kind + end); n != nil {
				s.hf[i][j] = n.Text
			}
		}
	}
	s.evenHF, s.firstHF = hf.Bool("differentOddEven", false), hf.Bool("differentFirst", false)
	s.fixedHF = !hf.Bool("scaleWithDoc", true)
	for _, k := range root.Kid("rowBreaks").All("brk") {
		s.rowBreaks[int(k.Int("id", 0))] = true
	}
	for _, k := range root.Kid("colBreaks").All("brk") {
		s.colBreak[int(k.Int("id", 0))] = true
	}
}

// readCols gives every column its place. A width counts digits of the usual
// font; its padding is part of the number.
func (s *sheet) readCols(root *ooxml.Node) {
	f := root.Kid("sheetFormatPr")
	usual := float64(min(255, max(1, f.Int("baseColWidth", 8))))*s.b.digit + 3.75
	if v, ok := parseNum(f.Attr("defaultColWidth")); ok && v > 0 {
		usual = min(v, 255) * s.b.digit
	}
	s.rowHeight = 15
	if v, ok := parseNum(f.Attr("defaultRowHeight")); ok && v > 0 {
		s.rowHeight = min(v, 409.5)
	}
	if f.Bool("zeroHeight", false) {
		s.rowHeight = 0
	}
	width := make([]float64, maxCol+1)
	s.colStyle = make([]int32, maxCol+1)
	for i := range width {
		width[i], s.colStyle[i] = usual, -1
	}
	next := 1 // columns come in order, so none is told about twice
	for _, k := range root.Kid("cols").All("col") {
		from, to := max(next, int(k.Int("min", 1))), min(maxCol, int(k.Int("max", 0)))
		w := usual
		if v, ok := parseNum(k.Attr("width")); ok && v >= 0 {
			w = min(v, 255) * s.b.digit
		}
		if k.Bool("hidden", false) {
			w = 0
		}
		for c := from; c <= to; c++ {
			width[c], s.colStyle[c] = w, int32(k.Int("style", -1))
		}
		next = max(next, to+1)
	}
	s.colX = make([]float64, maxCol+2)
	for c := 1; c <= maxCol; c++ {
		s.colX[c+1] = s.colX[c] + width[c]
	}
}

func (s *sheet) width(c int) float64 { return s.colX[c+1] - s.colX[c] }

func (s *sheet) readRows(root *ooxml.Node) {
	at := 0
	for _, n := range root.Kid("sheetData").All("row") {
		at = int(n.Int("r", int64(at+1)))
		if at < 1 || at > maxRow || s.rows[at] != nil {
			continue
		}
		r := &row{n: at, height: -1, style: -1}
		if n.Bool("customFormat", false) {
			r.style = int(n.Int("s", -1))
		}
		if v, ok := parseNum(n.Attr("ht")); ok && v >= 0 {
			r.height = min(v, 409.5)
		}
		if n.Bool("hidden", false) {
			r.height = 0
		}
		col := 0
		for _, k := range n.All("c") {
			c, formula := s.b.readCell(k)
			if name, _, ok := cellName(k.Attr("r")); ok {
				col = name
			} else {
				col++
			}
			if c.col = col; col < 1 || col > maxCol {
				continue
			}
			if formula != "" && len(s.open) < 100_000 {
				if s.open == nil {
					s.open = map[[2]int]string{}
				}
				s.open[[2]int{at, col}] = formula
			}
			r.cells = append(r.cells, c)
		}
		slices.SortStableFunc(r.cells, func(a, b cell) int { return a.col - b.col })
		s.rows[at] = r
		s.order = append(s.order, at)
	}
	slices.Sort(s.order)
}

// readCell also gives the formula of a cell whose result the file lacks.
func (b *book) readCell(n *ooxml.Node) (c cell, formula string) {
	c.style = int(n.Int("s", 0))
	v := ""
	if k := n.Kid("v"); k != nil {
		v = k.Text
	}
	switch n.Attr("t") {
	case "s":
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && i >= 0 && i < len(b.shared) {
			c.kind, c.runs = 't', b.shared[i]
		}
	case "inlineStr":
		c.kind, c.runs = 't', b.readRuns(n.Kid("is"))
	case "str", "d":
		c.kind, c.runs = 't', plain(v)
	case "e":
		c.kind, c.runs = 'e', plain(v)
	case "b":
		c.kind, c.num, _ = 'b', 0, 0
		if strings.TrimSpace(v) == "1" {
			c.num = 1
		}
	default:
		if x, ok := parseNum(strings.TrimSpace(v)); ok {
			c.kind, c.num = 'n', x
		}
	}
	if (c.kind == 't' || c.kind == 'e') && textOf(c.runs) == "" {
		c.kind = 0
	}
	if f := n.Kid("f"); f != nil && v == "" {
		formula = f.Text
	}
	return c, formula
}

func plain(s string) []run {
	if len(s) > maxText*4 {
		s = strings.ToValidUTF8(s[:maxText*4], "")
	}
	return []run{{text: unescape(s)}}
}

// readRuns reads a string with its looks; the reading aid rPh stays out.
func (b *book) readRuns(n *ooxml.Node) (out []run) {
	if n == nil {
		return nil
	}
	left := maxText
	add := func(t *ooxml.Node, f *font) {
		if t == nil || left <= 0 {
			return
		}
		text := plain(t.Text)[0].text
		left -= len(text) / 4
		out = append(out, run{text, f})
	}
	for _, k := range n.Kids {
		switch k.Name {
		case "t":
			add(k, nil)
		case "r":
			var own *font
			if pr := k.Kid("rPr"); pr != nil {
				f := b.st.readFont(pr)
				b.doc.Font(f.name, f.family)
				own = &f
			}
			add(k.Kid("t"), own)
		}
	}
	return out
}

// unescape undoes _x000D_, which stands for a character that XML cannot hold.
func unescape(s string) string {
	if !strings.Contains(s, "_x") {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(s); {
		if i+7 <= len(s) && s[i:i+2] == "_x" && s[i+6] == '_' {
			if v, err := strconv.ParseUint(s[i+2:i+6], 16, 16); err == nil {
				if v == '\t' || v == '\n' || v >= ' ' && v < 0xD800 {
					out.WriteRune(rune(v))
				}
				i += 7
				continue
			}
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

func (s *sheet) readMerges(root *ooxml.Node) {
	room := 2_000_000 // rows that merges may touch, all together
	for _, k := range root.Kid("mergeCells").All("mergeCell") {
		for _, m := range rects(k.Attr("ref")) {
			i, _ := slices.BinarySearch(s.order, m.r0)
			j, _ := slices.BinarySearch(s.order, m.r1+1)
			if room -= j - i + 1; room < 0 || len(s.merges) >= 50_000 {
				return
			}
			s.merges = append(s.merges, m)
			for _, n := range s.order[i:j] {
				s.rows[n].merges = append(s.rows[n].merges, m)
			}
		}
	}
}

// cell gives a cell of a row, or nil.
func (r *row) cell(c int) *cell {
	if r == nil {
		return nil
	}
	i, ok := slices.BinarySearchFunc(r.cells, c, func(a cell, c int) int { return a.col - c })
	if !ok {
		return nil
	}
	return &r.cells[i]
}

func (r *row) merged(c int) bool {
	return slices.ContainsFunc(r.merges, func(m rect) bool { return c >= m.c0 && c <= m.c1 })
}

// styleOf gives the number of the format of a place that may have no cell.
func (s *sheet) styleOf(r *row, c int) int {
	if k := r.cell(c); k != nil {
		return k.style
	}
	if r != nil && r.style >= 0 {
		return r.style
	}
	return int(max(0, s.colStyle[c]))
}

// measure finds out the heights that the file leaves open, where text runs
// over its neighbours, and where every row stands.
func (s *sheet) measure() {
	sum := 0.0
	for _, n := range s.order {
		r := s.rows[n]
		open := r.height < 0
		if open {
			r.height = s.rowHeight
		}
		for i := range r.cells {
			k := &r.cells[i]
			// A hidden column shows nothing and asks for no height.
			if k.kind == 0 || r.merged(k.col) || s.width(k.col) == 0 {
				continue
			}
			x := s.b.st.at(k.style)
			if open {
				f := s.b.st.fontAt(x.font)
				h := s.b.fonts.line(f) + .7
				if k.kind == 't' && strings.ContainsFunc(textOf(k.runs), func(r rune) bool { return r >= 0x2E80 }) {
					h = 1.45*f.size + .7 // East Asian fonts are higher
				}
				if k.kind == 't' && x.wrap && x.turn == 0 {
					h = heightOf(s.b.fonts.layOut(k.runs, f, s.width(k.col)-2*inset, true)) + .7
				}
				r.height = min(409.5, max(r.height, h))
			}
			if k.kind == 't' && x.turn == 0 && !x.wrap && !x.shrink {
				s.spill(r, k, x)
			}
		}
		s.extra = append(s.extra, sum)
		sum += r.height - s.rowHeight
	}
	s.extra = append(s.extra, sum)
}

const maxSpill = 256 // columns that one text may run over

func (s *sheet) spill(r *row, k *cell, x xf) {
	free := func(c int) bool {
		if c < 1 || c > maxCol || r.merged(c) {
			return false
		}
		o := r.cell(c)
		return o == nil || o.kind == 0
	}
	p := spill{k.col, k.col, k.col}
	if x.h == "centerContinuous" {
		for p.to-k.col < maxSpill && free(p.to+1) && s.b.st.at(s.styleOf(r, p.to+1)).h == "centerContinuous" {
			p.to++
		}
		if p.to > p.at {
			r.spills = append(r.spills, p)
			return
		}
	}
	over := s.b.fonts.width(k.runs, s.b.st.fontAt(x.font))*looseness(s.b.st.fontAt(x.font)) + float64(x.indent)*3*s.b.fonts.space(s.b.st.fontAt(0)) - s.width(k.col) + 2*inset
	if over <= 0 {
		return
	}
	left, right := 0.0, over
	switch x.h {
	case "right":
		left, right = over, 0
	case "center", "centerContinuous":
		left, right = over/2, over/2
	case "fill", "justify", "distributed":
		return
	}
	for left > 0 && k.col-p.from < maxSpill && free(p.from-1) {
		p.from--
		left -= s.width(p.from)
	}
	for right > 0 && p.to-k.col < maxSpill && free(p.to+1) {
		p.to++
		right -= s.width(p.to)
	}
	if p.from < p.to {
		r.spills = append(r.spills, p)
	}
}

func (s *sheet) height(r int) float64 {
	if k := s.rows[r]; k != nil {
		return k.height
	}
	return s.rowHeight
}

// rowY gives the upper edge of a row in points.
func (s *sheet) rowY(r int) float64 {
	i, _ := slices.BinarySearch(s.order, r)
	return float64(r-1)*s.rowHeight + s.extra[i]
}

// rowAt gives the row that holds a height, colAt the column that holds a width.
func (s *sheet) rowAt(y float64) int {
	return max(1, sort.Search(maxRow, func(r int) bool { return s.rowY(r+1) > y }))
}

func (s *sheet) colAt(x float64) int {
	return max(1, sort.Search(maxCol, func(c int) bool { return s.colX[c+1] > x }))
}

// used gives the last row and column that show something. Where many rows or
// columns behind the last text look the same, someone gave the whole sheet
// borders, and nobody wants a thousand pages of them.
func (s *sheet) used() (rows, cols int) {
	const sameRows, sameCols = 84, 30                      // as LibreOffice has it
	lookRow, lookCol := map[int]uint64{}, map[int]uint64{} // what the empty cells of each look like
	lastRow, lastCol := 0, 0
	for _, n := range s.order {
		r := s.rows[n]
		if r.height == 0 {
			continue
		}
		for _, k := range r.cells {
			if k.kind != 0 {
				rows, cols = n, max(cols, k.col)
			} else if s.b.st.shows(k.style) {
				lookRow[n] = lookRow[n]*31 + uint64(k.col)*maxRow + uint64(k.style) + 1
				lookCol[k.col] = lookCol[k.col]*31 + uint64(n)*maxRow + uint64(k.style) + 1
				lastRow, lastCol = n, max(lastCol, k.col)
			}
		}
		for _, p := range r.spills {
			cols = max(cols, p.to)
		}
	}
	rows, cols = formatted(rows, lastRow, sameRows, lookRow), formatted(cols, lastCol, sameCols, lookCol)
	for _, m := range s.merges {
		if k := s.rows[m.r0].cell(m.c0); k != nil && k.kind != 0 {
			rows, cols = max(rows, m.r1), max(cols, m.c1)
		}
	}
	for _, d := range s.drawings {
		if d.w > 0 && d.h > 0 {
			rows, cols = max(rows, s.rowAt(d.y+d.h-.01)), max(cols, s.colAt(d.x+d.w-.01))
		}
	}
	return rows, cols
}

// formatted goes on from the last row or column with text to the last one that
// shows, or to where the first long stretch of equal ones begins.
func formatted(text, last, same int, look map[int]uint64) int {
	for i := text + 1; i <= last; {
		j := i
		for j < last && look[j+1] == look[i] {
			j++
		}
		if j+1-i >= same {
			break
		}
		if look[i] != 0 {
			text = j
		}
		i = j + 1
	}
	return text
}

// parseNum reads a number as XML has it.
func parseNum(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}
