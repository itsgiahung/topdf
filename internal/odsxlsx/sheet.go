package odsxlsx

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itsgiahung/topdf/internal/odppptx"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// runT is one piece of a cell's text with the font it is written in.
type runT struct {
	text string
	font fontRec
	own  bool // the run has a look of its own
}

// cellData is one cell of a sheet.
type cellData struct {
	t     byte // 'n' number, 'b' boolean, 'e' error, 't' text
	num   float64
	runs  []runT
	style string
	fmt   string // a number format of its own, for dates and times without one
}

// rowData is what a row records beyond its cells.
type rowData struct {
	height float64 // points; 0 means: let the reader work it out
	hidden bool
	style  string // of its cells that name none
}

// colRun is a range of columns that share a width and a default cell style.
type colRun struct {
	from, to int
	width    float64 // points; 0 means the default of the sheet
	hidden   bool
	style    string
}

// rect is a range of cells, rows and columns counted from 1.
type rect struct{ r0, c0, r1, c1 int }

// pageSetup is how a sheet prints.
type pageSetup struct {
	paper              int
	land               bool
	margins            [4]float64 // left right top bottom, inches
	headRoom, footRoom float64    // inches that the header and the footer take
	header             float64    // inches from the top edge of the paper
	footer             float64    // inches from the bottom edge of the paper
	scale              int        // percent, 0 for "as wide as it fits"
	fit                bool
	fitW, fitH         int
	order              string // "overThenDown", or "" for down then over
	grid               bool
	heads              bool
	hCenter            bool
	vCenter            bool
	first              int
}

// headFoot is the header and footer of a sheet, as Excel codes.
type headFoot struct {
	oddH, oddF, evenH, evenF, firstH, firstF string
	even, first                              bool
}

// sheet is one table of the book.
type sheet struct {
	name           string
	hidden         bool
	rows           map[int]*rowData
	cells          map[int]map[int]*cellData
	merges         []rect
	cols           []colRun
	maxRow, maxCol int
	limRow, limCol int     // the box of the cells that hold something
	defH           float64 // points, the height of a row that says nothing
	setup          pageSetup
	hf             headFoot
	area           []rect
	titRows        [][2]int
	titCols        [][2]int
	rowBrk, colBrk []int
	conds          []*condFmt
	frames         []frame
	hasDrawing     bool
}

const (
	maxMerge = 20000
	maxRowN  = 1048576
	maxColN  = 16384
)

// readSheet reads one table of the body.
func (b *book) readSheet(tbl *el) *sheet {
	s := &sheet{name: tbl.attr("name"), rows: map[int]*rowData{}, cells: map[int]map[int]*cellData{},
		defH: points2inch(0.1789), setup: defaultSetup()}
	if s.name == "" {
		s.name = "Sheet" + strconv.Itoa(len(b.sheets)+1)
	}
	s.limRow, s.limCol = b.extent(tbl)
	s.hidden = tbl.attr("display") == "false" || tbl.kid("table-properties").attr("display") == "false"
	if st := b.lastOf("table", tbl.attr("style-name")); st != nil {
		if st.kid("table-properties").attr("display") == "false" {
			s.hidden = true
		}
	}
	row := 1
	b.readCols(s, tbl, &[1]int{1})
	b.readGroups(s, tbl, &row)
	b.readPageSetup(s, tbl)
	b.readAreas(s, tbl)
	b.readConds(s, tbl)
	for _, sh := range tbl.all("shapes") {
		for _, k := range sh.kids {
			if odppptx.Drawn(k.name) {
				s.frames = append(s.frames, frame{node: k})
			}
		}
	}
	return s
}

func points2inch(in float64) float64 { return in * 72 }

func defaultSetup() pageSetup {
	return pageSetup{paper: 9, margins: [4]float64{.7874, .7874, .7874, .7874},
		header: .3937, footer: .3937, scale: 100, fitW: 1, fitH: 1}
}

// readCols reads the column records of a table and of the groups inside it.
func (b *book) readCols(s *sheet, tbl *el, col *[1]int) {
	for _, k := range tbl.kids {
		switch k.name {
		case "table-column":
			repeat := k.spanAttr("number-columns-repeated", maxColN)
			if repeat < 1 || col[0] > maxColN {
				continue
			}
			to := min(col[0]+repeat-1, maxColN)
			run := colRun{from: col[0], to: to, style: k.attr("default-cell-style-name"),
				hidden: hides(k)}
			if st := b.lastOf("table-column", k.attr("style-name")); st != nil {
				cp := st.kid("table-column-properties")
				if v, ok := points(cp.attr("column-width")); ok && v > 0 {
					run.width = v
				}
				if cp.attr("break-before") == "page" && col[0] > 1 {
					s.colBrk = append(s.colBrk, col[0]-1)
				}
			}
			if run.width > 0 || run.style != "" || run.hidden {
				s.cols = append(s.cols, run)
			}
			col[0] = to + 1
		case "table-column-group", "table-columns":
			b.readCols(s, k, col)
		case "table-header-columns":
			from := col[0]
			b.readCols(s, k, col)
			if col[0] > from {
				s.titCols = append(s.titCols, [2]int{from, col[0] - 1})
			}
		}
	}
}

// lastOf follows a style chain and gives the style that ends it.
func (b *book) lastOf(family, name string) *el {
	chain := b.chain(family, name)
	if len(chain) == 0 {
		return nil
	}
	return chain[len(chain)-1]
}

// extent gives the box of the cells that hold a value or a merged range. A
// background or a border outside it is not printed, and costs nothing.
func (b *book) extent(tbl *el) (rows, cols int) {
	row := 1
	var walk func(n *el)
	walk = func(n *el) {
		for _, k := range n.kids {
			switch k.name {
			case "table-row":
				repeat := k.spanAttr("number-rows-repeated", maxRowN)
				if c, ok := rowReach(k); ok {
					rows = max(rows, min(row+repeat-1, maxRowN))
					cols = max(cols, c)
				}
				row += repeat
			case "table-row-group", "table-rows", "table-header-rows":
				walk(k)
			}
		}
	}
	walk(tbl)
	return rows, cols
}

// rowReach gives the last column a row fills and whether it fills anything.
func rowReach(rn *el) (int, bool) {
	col, found, last := 1, false, 0
	for _, k := range rn.kids {
		if k.name != "table-cell" && k.name != "covered-table-cell" {
			continue
		}
		repeat := k.spanAttr("number-columns-repeated", maxColN)
		spanned := k.spanAttr("number-columns-spanned", maxColN) > 1 || k.spanAttr("number-rows-spanned", maxRowN) > 1
		if k.name == "table-cell" && (spanned || k.attr("value-type") != "" || k.has("value") ||
			k.has("boolean-value") || k.has("date-value") || k.has("time-value") || k.has("string-value") || len(k.all("p")) > 0) {
			found = true
			last = max(last, min(col+max(repeat, k.spanAttr("number-columns-spanned", maxColN))-1, maxColN))
		}
		col += repeat
	}
	return last, found
}

// readGroups walks the rows of a table, through whatever groups they are in.
func (b *book) readGroups(s *sheet, n *el, row *int) {
	for _, k := range n.kids {
		switch k.name {
		case "table-row":
			b.readRow(s, k, row)
		case "table-row-group", "table-rows":
			b.readGroups(s, k, row)
		case "table-header-rows":
			from := *row
			b.readGroups(s, k, row)
			if *row > from {
				s.titRows = append(s.titRows, [2]int{from, *row - 1})
			}
		}
	}
}

// readRow reads one row, and the rows it repeats, and moves on.
func (b *book) readRow(s *sheet, rn *el, row *int) {
	repeat := rn.spanAttr("number-rows-repeated", maxRowN)
	info := &rowData{style: rn.attr("default-cell-style-name"), hidden: hides(rn)}
	if st := b.lastOf("table-row", rn.attr("style-name")); st != nil {
		rp := st.kid("table-row-properties")
		if v, ok := points(rp.attr("row-height")); ok && v > 0 {
			info.height = v
		}
		if rp.attr("break-before") == "page" && *row > 1 {
			s.rowBrk = append(s.rowBrk, *row-1)
		}
	}
	r := *row
	cells := b.readCells(s, rn, r, info.style)
	*row += repeat
	// The endless rows at the end of a sheet show nothing, or only a background
	// that nobody means to print.
	n := min(repeat, maxRowN-r+1)
	if r > s.limRow && n > 1000 {
		return
	}
	b.take(n)
	for i := range n {
		at := r + i
		s.rows[at] = info
		for c, cd := range cells {
			b.put(s, at, c, cd)
		}
	}
}

// hides tells whether a row or a column is hidden, by hand or by a filter.
func hides(e *el) bool {
	v := e.attr("visibility")
	return v == "collapse" || v == "filter"
}

// put stores a cell.
func (b *book) put(s *sheet, r, c int, cd *cellData) {
	if r < 1 || c < 1 || r > maxRowN || c > maxColN {
		return
	}
	row := s.cells[r]
	if row == nil {
		row = map[int]*cellData{}
		s.cells[r] = row
	}
	row[c] = cd
	s.maxRow, s.maxCol = max(s.maxRow, r), max(s.maxCol, c)
	b.take(1)
}

// readCells reads the cells of one row. It leaves out the cells that show
// nothing, so that a repeated empty tail of a million columns costs nothing.
// style is that of the cells that name none, before the one of their column.
func (b *book) readCells(s *sheet, rn *el, row int, style string) map[int]*cellData {
	cells := map[int]*cellData{}
	col := 1
	for _, k := range rn.kids {
		if k.name != "table-cell" && k.name != "covered-table-cell" {
			continue
		}
		repeat := k.spanAttr("number-columns-repeated", maxColN)
		cd := &cellData{style: k.attr("style-name")}
		cols := k.spanAttr("number-columns-spanned", maxColN)
		rows := k.spanAttr("number-rows-spanned", maxRowN)
		merged := cols > 1 || rows > 1
		if merged && k.name == "table-cell" {
			b.merge(s, rect{row, col, row + rows - 1, col + cols - 1})
		}
		for _, k := range k.kids {
			if odppptx.Drawn(k.name) {
				s.frames = append(s.frames, frame{node: k, row: row, col: col})
			}
		}
		if cd.style == "" {
			cd.style = style
		}
		if cd.style == "" {
			// Columns may differ in their style, so each cell is on its own.
			n := repeat
			if n > 100 && col+n > s.limCol { // the endless tail of a row
				n = max(1, s.limCol-col+1)
			}
			for i := 0; i < n && col+i <= maxColN; i++ {
				own := &cellData{style: s.colStyle(col + i)}
				if b.value(own, k); own.t != 0 || merged || b.shows(own.style) {
					b.take(1)
					cells[col+i] = own
				}
			}
			col += repeat
			continue
		}
		b.value(cd, k)
		n := 0
		if cd.t != 0 || merged { // a value or a merged range always shows
			n = repeat
		} else if b.shows(cd.style) {
			if n = repeat; n > 100 && col+n > s.limCol { // the endless tail of a row
				n = max(0, s.limCol-col+1)
			}
		}
		for i := 0; i < n && col+i <= maxColN; i++ {
			cells[col+i] = cd
		}
		col += repeat
	}
	return cells
}

// colStyle is the style of the cells of a column that name none.
func (s *sheet) colStyle(c int) string {
	i, ok := slices.BinarySearchFunc(s.cols, c, func(r colRun, c int) int {
		if r.to < c {
			return -1
		} else if r.from > c {
			return 1
		}
		return 0
	})
	if !ok {
		return ""
	}
	return s.cols[i].style
}

// take counts work and stops the conversion when the book is full.
func (b *book) take(n int) {
	if b.cells += n; b.cells > maxCells {
		// The bound is deep inside the reading; a panic carries it out and
		// ToXlsx turns it back into ErrTooBig.
		panic(ooxml.ErrTooBig)
	}
}

// shows tells whether a cell that holds no value still puts something on the
// paper: a background or a border. A repeated tail of cells that do not is
// dropped, so that it costs nothing.
func (b *book) shows(name string) bool {
	p := b.cellProps(name)
	return p.fill != "" || p.border != [4]edge{}
}

// merge records a merged range.
func (b *book) merge(s *sheet, m rect) {
	if m.r0 < 1 || m.c0 < 1 || m.r1 < m.r0 || m.c1 < m.c0 || len(s.merges) >= maxMerge {
		return
	}
	if (m.r1-m.r0+1)*(m.c1-m.c0+1) > maxCells {
		panic(ooxml.ErrTooBig)
	}
	s.merges = append(s.merges, m)
}

// value fills a cell from its attributes and from its paragraphs.
func (b *book) value(cd *cellData, k *el) {
	switch k.attr("value-type") {
	case "float", "percentage", "currency":
		if f, ok := num(k.attr("value")); ok {
			cd.t, cd.num = 'n', f
			return
		}
	case "date":
		if f, ok := dateSerial(k.attr("date-value")); ok {
			cd.t, cd.num = 'n', f
			cd.fmt = b.dateFormat(cd.style, "m/d/yyyy")
			return
		}
	case "time":
		if f, ok := duration(k.attr("time-value")); ok {
			cd.t, cd.num = 'n', f
		} else if f, ok := dateSerial(k.attr("date-value")); ok {
			cd.t, cd.num = 'n', f
		}
		cd.fmt = b.dateFormat(cd.style, "h:mm:ss")
		if cd.t != 0 {
			return
		}
	case "boolean":
		cd.t = 'b'
		if k.attr("boolean-value") == "true" {
			cd.num = 1
		}
		return
	}
	cd.runs = b.runs(k, cd.style)
	if len(cd.runs) == 0 {
		if s := k.attr("string-value"); s != "" {
			cd.runs = []runT{{text: s, font: b.cellProps(cd.style).font}}
		}
	}
	if len(cd.runs) == 0 {
		return
	}
	cd.t = 't'
	if k.has("formula") && isError(cd.runs) {
		cd.t = 'e'
	}
}

// dateFormat gives the format of a date or time cell that has no data style of
// its own: a plain one, so that it does not print as a number.
func (b *book) dateFormat(styleName, plain string) string {
	if b.cellProps(styleName).num == "" {
		return plain
	}
	return ""
}

func textOf(runs []runT) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.text)
	}
	return b.String()
}

// isError tells whether the text of a cell is an error that a formula left,
// which Excel shows in the middle of the cell.
func isError(runs []runT) bool {
	switch textOf(runs) {
	case "#DIV/0!", "#N/A", "#NAME?", "#NULL!", "#NUM!", "#REF!", "#VALUE!", "#FMT":
		return true
	}
	return false
}

// runs reads the paragraphs of a cell as runs of text.
func (b *book) runs(k *el, styleName string) (out []runT) {
	font := b.cellProps(styleName).font
	first := true
	for _, p := range k.kids {
		switch p.name {
		case "p", "h":
			if !first {
				out = append(out, runT{text: "\n", font: font})
			}
			first = false
			b.paraRuns(p, font, &out, 0)
		}
	}
	return out
}

// paraRuns reads one paragraph: its text, its spans and its white space.
func (b *book) paraRuns(p *el, font fontRec, out *[]runT, depth int) {
	if depth > 20 {
		return
	}
	space := false
	// put adds text to the runs, in the font that is in force.
	put := func(s string, font fontRec) {
		if s == "" || len(*out) > maxRunsInCell {
			return
		}
		if n := len(*out); n > 0 && !(*out)[n-1].own && (*out)[n-1].text != "\n" && fontKey((*out)[n-1].font) == fontKey(font) {
			(*out)[n-1].text += s
			return
		}
		*out = append(*out, runT{text: s, font: font})
	}
	// raw adds text that keeps its spaces: text:s, a tab, a line break.
	raw := func(s string, font fontRec) {
		space = false
		put(s, font)
	}
	var walk func(n *el, font fontRec)
	walk = func(n *el, font fontRec) {
		for _, c := range n.kids {
			switch c.name {
			case "#text":
				if n := len(*out); n > 0 && (*out)[n-1].text == "\n" {
					space = false
				}
				put(collapse(c.text, &space), font)
			case "s":
				raw(strings.Repeat(" ", min(c.intAttr("c", 1), 1000)), font)
			case "tab":
				raw("\t", font)
			case "line-break":
				raw("\n", font)
			case "span", "a":
				inner, own := font, false
				if sn := c.attr("style-name"); sn != "" {
					inner, own = b.runProps(font, sn), true
				}
				before := len(*out)
				walk(c, inner)
				if own {
					for i := before; i < len(*out); i++ {
						(*out)[i].own = true
					}
				}
			}
		}
	}
	walk(p, font)
}

// collapse joins the white space of the file into single spaces, as ODF asks:
// only text:s keeps more than one.
func collapse(s string, space *bool) string {
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			*space = true
			continue
		}
		if *space {
			b.WriteByte(' ')
			*space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// dateSerial turns an ODF date into an Excel serial number.
func dateSerial(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	switch len(s) {
	case 0:
		return 0, false
	}
	for _, layout := range [...]string{"2006-01-02T15:04:05.999999999Z07:00", "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return serialOf(t), true
		}
	}
	return 0, false
}

// serialOf turns a date into the days since 1899-12-30, the way Excel counts
// them, with its leap day that never was.
func serialOf(t time.Time) float64 {
	y, mo, d := t.Date()
	h, mi, sec := t.Clock()
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	days := float64((time.Date(y, mo, d, 0, 0, 0, 0, time.UTC).Unix() - base.Unix()) / 86400) // Sub ends after 292 years
	if y < 1900 || (y == 1900 && mo < 3) {
		days--
	}
	return days + float64(h*3600+mi*60+sec)/86400 + float64(t.Nanosecond())/86400e9
}

// duration turns an ODF duration such as PT12H30M00S into a part of a day.
func duration(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "P")
	days, clock, _ := strings.Cut(s, "T")
	total, n := 0.0, ""
	for _, r := range days {
		if r >= '0' && r <= '9' || r == '.' {
			n += string(r)
			continue
		}
		if v, ok := num(n); ok && r == 'D' {
			total += v * 86400
		}
		n = ""
	}
	n = ""
	for _, r := range clock {
		if r >= '0' && r <= '9' || r == '.' {
			n += string(r)
			continue
		}
		unit := 0.0
		switch r {
		case 'H':
			unit = 3600
		case 'M':
			unit = 60
		case 'S':
			unit = 1
		}
		if v, ok := num(n); ok {
			total += v * unit
		}
		n = ""
	}
	if neg {
		total = -total
	}
	return total / 86400, true
}
