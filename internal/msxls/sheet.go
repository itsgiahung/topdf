package msxls

import (
	"math"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// coord names a cell by its row and column, both from 0.
type coord struct{ row, col int }

// cell is one cell of a sheet, with the value the file has saved.
type cell struct {
	xf   int
	kind byte // 'l' blank, 'n' number, 's' string, 'b' boolean, 'e' error
	num  float64
	text string
	runs []run
	err  string
}

// rowInfo is what a ROW record says of one row.
type rowInfo struct {
	height             int
	flat, hidden       bool
	outline, collapsed bool
	mismatch           bool
}

// colInfo is what a COLINFO record says of a stretch of columns.
type colInfo struct {
	width     int
	outline   int
	hidden    bool
	collapsed bool
}

// page is how a sheet is put on paper.
type page struct {
	set                             bool
	fit                             bool
	paper, scale, start, fitW, fitH int
	options, hdpi, vdpi, copies     int
	margin                          [6]float64
	seen                            [6]bool
	heads, grid, centre             bool
	mid                             bool
	headT, footT                    string
}

// sheet is one sheet of the workbook, a chart sheet as well.
type sheet struct {
	book  *book
	name  string
	state int // 0 visible, 1 hidden, 2 very hidden
	kind  int
	index int // among all the sheets of the file
	all   []record

	cells     map[coord]cell
	rows      map[int]rowInfo
	cols      map[int]colInfo
	merges    [][4]int
	rowBreaks []int
	colBreaks []int
	height    int
	flat      bool
	std, def  int
	page      page
	conds     conds
}

// put keeps a cell, unless the record names one outside the sheet.
func (s *sheet) put(row, col, xf int, c cell) {
	if row < 0 || row > 65535 || col < 0 || col > 255 {
		return
	}
	s.book.spend(48) // sheets of a crafted file may share their cells
	c.xf = xf
	s.cells[coord{row, col}] = c
}

// f64 reads a number of the file, 0 past its end.
func f64(data []byte, at int) float64 {
	b := cfb.Cut(data, at, 8)
	if b == nil {
		return 0
	}
	return math.Float64frombits(uint64(cfb.U32(b, 0)) | uint64(cfb.U32(b, 4))<<32)
}

// rk unpacks the small number an RK record holds.
func rk(v uint32) float64 {
	var f float64
	if v&2 != 0 {
		f = float64(int32(v) >> 2)
	} else {
		f = math.Float64frombits(uint64(v&^3) << 32)
	}
	if v&1 != 0 {
		f /= 100
	}
	return f
}

// read reads the records of a sheet.
func (s *sheet) read(b *book) {
	s.cells = map[coord]cell{}
	s.rows = map[int]rowInfo{}
	s.cols = map[int]colInfo{}
	s.height = -1
	s.page.margin = [6]float64{0.75, 0.75, 1, 1, 0.5, 0.5}
	rs := primary(s.all)
	b.spend(len(rs) * 4)
	var pending *coord
	for i, r := range rs {
		d := r.body
		switch r.kind {
		case recNumber, recNumber2:
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4), cell{kind: 'n', num: f64(d, 6)})
		case recInteger2:
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4), cell{kind: 'n', num: float64(cfb.U16(d, 6))})
		case recLabel, recLabel2:
			wide := 2
			if b.biff == 20 {
				wide = 1
			}
			text, _ := b.text(d, 6, wide)
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4), cell{kind: 's', text: text})
		case recLabelSST:
			index := cfb.U32(d, 6)
			c := cell{kind: 's'}
			if index < len(b.sst) {
				c.text, c.runs = b.sst[index].text, b.sst[index].runs
			}
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4), c)
		case recRString:
			text, at := b.text(d, 6, 2)
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4),
				cell{kind: 's', text: text, runs: b.runs(d, at)})
		case recRK:
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4), cell{kind: 'n', num: rk(uint32(cfb.U32(d, 6)))})
		case recMulRK:
			row, first := cfb.U16(d, 0), cfb.U16(d, 2)
			for i := range min(cfb.U16(d, len(d)-2)-first+1, (len(d)-6)/6) {
				at := 4 + i*6
				s.put(row, first+i, cfb.U16(d, at), cell{kind: 'n', num: rk(uint32(cfb.U32(d, at+2)))})
			}
		case recBoolErr:
			row, col, xf := cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4)
			if cfb.U8(d, 7) != 0 {
				s.put(row, col, xf, cell{kind: 'e', err: errorName(cfb.U8(d, 6))})
			} else {
				s.put(row, col, xf, cell{kind: 'b', num: float64(cfb.U8(d, 6))})
			}
		case recBlank, recBlank2:
			s.put(cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4), cell{kind: 'l'})
		case recMulBlank:
			row, first := cfb.U16(d, 0), cfb.U16(d, 2)
			for i := range min(cfb.U16(d, len(d)-2)-first+1, (len(d)-6)/2) {
				s.put(row, first+i, cfb.U16(d, 4+i*2), cell{kind: 'l'})
			}
		case recFormula, recFormula8:
			row, col, xf := cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4)
			c, text := formulaResult(d)
			s.put(row, col, xf, c)
			if text {
				pending = &coord{row, col}
			}
		case recString:
			if pending != nil {
				text := b.long(rs[i:])
				if c, ok := s.cells[*pending]; ok {
					c.text = text
					s.cells[*pending] = c
				}
				pending = nil
			}
		case recRow:
			height := cfb.U16(d, 6)
			flags := cfb.U32(d, 12)
			s.rows[cfb.U16(d, 0)] = rowInfo{
				height: height & 0x7FFF, flat: height>>15&1 != 0,
				outline: flags&7 != 0, hidden: flags>>5&1 != 0,
				collapsed: flags>>4&1 != 0, mismatch: flags>>6&1 != 0,
			}
		case recColInfo:
			info := colInfo{
				width: cfb.U16(d, 4), hidden: cfb.U16(d, 8)&1 != 0,
				outline: cfb.U16(d, 8) >> 8 & 7, collapsed: cfb.U16(d, 8)>>12&1 != 0,
			}
			b.spend(256)
			for col := cfb.U16(d, 0); col <= min(cfb.U16(d, 2), 255); col++ {
				s.cols[col] = info
			}
		case recDefRowHeight:
			if len(d) >= 4 {
				s.flat, s.height = cfb.U16(d, 0)>>1&1 != 0, cfb.U16(d, 2)
			} else if len(d) >= 2 {
				s.height = cfb.U16(d, 0)
			}
		case recDefColWidth:
			s.def = cfb.U16(d, 0)
		case recStandardWidth:
			s.std = cfb.U16(d, 0)
		case recCondFmt, recCondFmt12:
			s.readCondFmt(r)
		case recCF, recCF12:
			s.readCF(r)
		case recCFEx:
			s.readCFEx(d)
		case recMergeCells:
			b.spend(len(d))
			for i := range min(cfb.U16(d, 0), (len(d)-2)/8) {
				at := 2 + i*8
				s.merges = append(s.merges, [4]int{cfb.U16(d, at), cfb.U16(d, at+2), cfb.U16(d, at+4), cfb.U16(d, at+6)})
			}
		case recWSBool:
			s.page.fit = cfb.U16(d, 0)&0x0100 != 0
		case recSetup:
			s.readSetup(d)
		case recHeader, recFooter:
			text, _ := b.text(d, 0, 2)
			if r.kind == recHeader {
				s.page.headT = text
			} else {
				s.page.footT = text
			}
		case recMarginLeft, recMarginRight, recMarginTop, recMarginBottom:
			at := map[int]int{recMarginLeft: 0, recMarginRight: 1, recMarginTop: 2, recMarginBottom: 3}[r.kind]
			s.page.margin[at], s.page.seen[at] = f64(d, 0), true
		case recPrintHeadings:
			s.page.heads = cfb.U16(d, 0) != 0
		case recPrintGrid:
			s.page.grid = cfb.U16(d, 0) != 0
		case recHCentre:
			s.page.centre = cfb.U16(d, 0) != 0
		case recVCentre:
			s.page.mid = cfb.U16(d, 0) != 0
		case recVBreaks, recHBreaks:
			b.spend(len(d))
			size := 6
			if b.biff < 80 {
				size = 2
			}
			for i := range min(cfb.U16(d, 0), (len(d)-2)/size) {
				if r.kind == recVBreaks {
					s.colBreaks = append(s.colBreaks, cfb.U16(d, 2+i*size))
				} else {
					s.rowBreaks = append(s.rowBreaks, cfb.U16(d, 2+i*size))
				}
			}
		}
	}
	if s.kind == 2 {
		s.cells = map[coord]cell{} // those of a chart sheet are the numbers of its chart
	}
}

// formulaResult gives what a formula computed the last time the file was saved.
func formulaResult(d []byte) (cell, bool) {
	raw := cfb.Cut(d, 6, 8)
	if len(raw) < 8 {
		return cell{kind: 'l'}, false
	}
	if cfb.U16(raw, 6) != 0xFFFF {
		return cell{kind: 'n', num: f64(raw, 0)}, false
	}
	switch cfb.U8(raw, 0) {
	case 0:
		return cell{kind: 's'}, true // the text follows in a STRING record
	case 1:
		return cell{kind: 'b', num: float64(cfb.U8(raw, 2))}, false
	case 2:
		return cell{kind: 'e', err: errorName(cfb.U8(raw, 2))}, false
	}
	return cell{kind: 'l'}, false
}

func (s *sheet) readSetup(d []byte) {
	if len(d) < 34 {
		return
	}
	p := &s.page
	p.set = true
	p.paper, p.scale, p.start = cfb.U16(d, 0), cfb.U16(d, 2), cfb.U16(d, 4)
	p.fitW, p.fitH = cfb.U16(d, 6), cfb.U16(d, 8)
	p.options, p.hdpi, p.vdpi, p.copies = cfb.U16(d, 10), cfb.U16(d, 12), cfb.U16(d, 14), cfb.U16(d, 32)
	p.margin[4], p.seen[4] = f64(d, 16), true
	p.margin[5], p.seen[5] = f64(d, 24), true
}

// errorNames are the errors a cell may hold, from [MS-XLS] 2.5.10.
var errorNames = map[int]string{
	0x00: "#NULL!", 0x07: "#DIV/0!", 0x0F: "#VALUE!", 0x17: "#REF!",
	0x1D: "#NAME?", 0x24: "#NUM!", 0x2A: "#N/A", 0x2B: "#GETTING_DATA",
}

func errorName(n int) string {
	if s, ok := errorNames[n]; ok {
		return s
	}
	return "#VALUE!"
}
