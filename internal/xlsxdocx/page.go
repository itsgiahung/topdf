package xlsxdocx

import "slices"

// page is one printed page: its rows and columns, repeated titles first. Row
// or column 0 stands for the headings.
type page struct {
	s                *sheet
	rows, cols       []int
	ys, xs           []float64 // their edges on the page from the corner of the table, points
	headRows, headCs int       // how many of them are titles or headings
	scale            float64
	left, top        float64 // the corner of the table on the paper
	number           int
	first            bool // of its sheet
}

const headingWidth = 26 // points, for the numbers of rows

func (s *sheet) size() (w, h float64) {
	if s.landscape {
		return s.paper[1], s.paper[0]
	}
	return s.paper[0], s.paper[1]
}

// room is what the margins leave for cells.
func (s *sheet) room() (w, h float64) {
	w, h = s.size()
	return max(36, w-s.margin[0]-s.margin[1]), max(36, h-s.margin[2]-s.margin[3])
}

func (s *sheet) rowSpan(a, z int) float64 { return s.rowY(z+1) - s.rowY(a) }
func (s *sheet) colSpan(a, z int) float64 { return s.colX[z+1] - s.colX[a] }

// split cuts from..to into pages of the given room; titles go on every page
// behind the one that they are part of.
func split(from, to int, room float64, size func(int) float64, breaks map[int]bool, title [2]int, titleSize float64, most int) (out [][2]int) {
	used := func(first int) float64 {
		if title[0] > 0 && first > title[0] {
			return titleSize
		}
		return 0
	}
	start, sum := from, used(from)
	for i := from; i <= to; i++ {
		h := size(i)
		if i > start && (h > 0 && sum+h > room+.05 || breaks[i-1]) {
			out = append(out, [2]int{start, i - 1})
			if len(out) > most {
				return out
			}
			start, sum = i, used(i)
		}
		sum += h
	}
	return append(out, [2]int{start, to})
}

func (s *sheet) splitRows(a rect, scale float64, breaks map[int]bool, most int) [][2]int {
	_, h := s.room()
	h /= scale
	if s.headings {
		h -= 15
	}
	size := 0.0
	if s.titleRows[0] > 0 {
		size = s.rowSpan(s.titleRows[0], s.titleRows[1])
	}
	next := 0 // the rows come in order, so there is no need to look each one up
	return split(a.r0, a.r1, h, func(r int) float64 {
		for next < len(s.order) && s.order[next] < r {
			next++
		}
		if next < len(s.order) && s.order[next] == r {
			return s.rows[r].height
		}
		return s.rowHeight
	}, breaks, s.titleRows, size, most)
}

func (s *sheet) splitCols(a rect, scale float64, breaks map[int]bool, most int) [][2]int {
	w, _ := s.room()
	w /= scale
	if s.headings {
		w -= headingWidth
	}
	size := 0.0
	if s.titleCols[0] > 0 {
		size = s.colSpan(s.titleCols[0], s.titleCols[1])
	}
	return split(a.c0, a.c1, w, s.width, breaks, s.titleCols, size, most)
}

// fit gives the largest scale in percent, at most 100, that prints the areas
// on as many pages as asked for.
func (s *sheet) fit(areas []rect) float64 {
	ok := func(percent int) bool {
		for _, a := range areas {
			if s.fitWide > 0 && len(s.splitCols(a, float64(percent)/100, nil, s.fitWide)) > s.fitWide ||
				s.fitTall > 0 && len(s.splitRows(a, float64(percent)/100, nil, s.fitTall)) > s.fitTall {
				return false
			}
		}
		return true
	}
	low, high := 10, 100
	for low < high {
		if mid := (low + high + 1) / 2; ok(mid) {
			low = mid
		} else {
			high = mid - 1
		}
	}
	return float64(low) / 100
}

// pages gives the printed pages of a sheet, at most room.
func (s *sheet) pages(room int) (out []*page) {
	if room <= 0 {
		return nil
	}
	if s.chart {
		if len(s.drawings) == 0 {
			return nil
		}
		return []*page{{s: s, scale: 1, left: s.margin[0], top: s.margin[2]}}
	}
	areas := s.areas
	if len(areas) == 0 {
		r, c := s.used()
		if r == 0 || c == 0 {
			return nil
		}
		areas = []rect{{1, 1, r, c}}
	} else if r, c := s.used(); true { // an area may name whole columns
		areas = slices.Clone(areas)
		for i, a := range areas {
			if a.r1 == maxRow {
				areas[i].r1 = max(a.r0, r)
			}
			if a.c1 == maxCol {
				areas[i].c1 = max(a.c0, c)
			}
		}
	}
	scale, rowBreaks, colBreaks := s.scale, s.rowBreaks, s.colBreak
	if scale == 0 {
		// Excel keeps the page breaks of a direction that is not fitted.
		scale = s.fit(areas)
		if s.fitTall > 0 {
			rowBreaks = nil
		}
		if s.fitWide > 0 {
			colBreaks = nil
		}
	}
	tried := 0
	for _, a := range areas {
		rows, cols := s.splitRows(a, scale, rowBreaks, 5000), s.splitCols(a, scale, colBreaks, 5000)
		at := func(i, j int) (r, c [2]int) { return rows[j], cols[i] }
		bands, long := len(cols), len(rows)
		if s.across {
			at = func(i, j int) (r, c [2]int) { return rows[i], cols[j] }
			bands, long = long, bands
		}
		for i := range bands {
			// Excel prints every page of a band up to the last one with something in it.
			end := long
			for ; end > 0; end-- {
				if tried++; tried > 20_000 {
					return out
				}
				if r, c := at(i, end-1); s.shows(rect{r[0], c[0], r[1], c[1]}) {
					break
				}
			}
			for j := range end {
				if len(out) >= room {
					return out
				}
				r, c := at(i, j)
				if s.b.saving && j < end-1 && !s.shows(rect{r[0], c[0], r[1], c[1]}) {
					continue
				}
				out = append(out, s.page(r, c, scale))
			}
		}
	}
	return out
}

// shows tells whether there is anything to see in a part of the sheet.
func (s *sheet) shows(a rect) bool {
	for c := a.c0; c <= a.c1; c++ {
		if s.colStyle[c] >= 0 && s.b.st.marked(int(s.colStyle[c])) && s.width(c) > 0 {
			return true
		}
	}
	i, _ := slices.BinarySearch(s.order, a.r0)
	for ; i < len(s.order) && s.order[i] <= a.r1; i++ {
		r := s.rows[s.order[i]]
		if r.height == 0 {
			continue
		}
		j, _ := slices.BinarySearchFunc(r.cells, a.c0, func(k cell, c int) int { return k.col - c })
		for ; j < len(r.cells) && r.cells[j].col <= a.c1; j++ {
			if k := r.cells[j]; s.width(k.col) > 0 && s.counts(k) {
				return true
			}
		}
		for _, p := range r.spills {
			if p.from <= a.c1 && p.to >= a.c0 {
				return true
			}
		}
	}
	// A merged range with something in it shows on every page that it reaches.
	if s.b.work -= len(s.merges); s.b.work > 0 {
		for _, m := range s.merges {
			if m.r0 <= a.r1 && m.r1 >= a.r0 && m.c0 <= a.c1 && m.c1 >= a.c0 {
				if k := s.rows[m.r0].cell(m.c0); k != nil && k.kind != 0 {
					return true
				}
			}
		}
	}
	for _, d := range s.drawings {
		if d.x < s.colX[a.c1+1] && d.x+d.w > s.colX[a.c0] && d.y < s.rowY(a.r1+1) && d.y+d.h > s.rowY(a.r0) {
			return true
		}
	}
	return false
}

func (s *sheet) page(r, c [2]int, scale float64) *page {
	p := &page{s: s, scale: scale}
	if s.headings {
		p.rows, p.cols = []int{0}, []int{0}
	}
	if t := s.titleRows; t[0] > 0 && r[0] > t[0] {
		p.rows = s.seen(p.rows, t[0], min(t[1], r[0]-1), s.height)
	}
	if t := s.titleCols; t[0] > 0 && c[0] > t[0] {
		p.cols = s.seen(p.cols, t[0], min(t[1], c[0]-1), s.width)
	}
	p.headRows, p.headCs = len(p.rows), len(p.cols)
	p.rows = s.seen(p.rows, r[0], r[1], s.height)
	p.cols = s.seen(p.cols, c[0], c[1], s.width)
	w, h := s.room()
	p.ys, p.xs = []float64{0}, []float64{0}
	for _, r := range p.rows {
		size := 15.0
		if r > 0 {
			size = s.height(r)
		}
		p.ys = append(p.ys, min(h, p.ys[len(p.ys)-1]+size*scale)) // a row may be higher than the page
	}
	for _, c := range p.cols {
		size := float64(headingWidth)
		if c > 0 {
			size = s.width(c)
		}
		p.xs = append(p.xs, min(w, p.xs[len(p.xs)-1]+size*scale))
	}
	p.left, p.top = s.margin[0], s.margin[2]
	if s.middleH {
		p.left += (w - p.xs[len(p.xs)-1]) / 2
	}
	if s.middleV {
		p.top += (h - p.ys[len(p.ys)-1]) / 2
	}
	return p
}

// seen adds the numbers from a to z that are not hidden.
func (s *sheet) seen(list []int, a, z int, size func(int) float64) []int {
	for i := a; i <= z && len(list) < 20_000; i++ {
		if size(i) > 0 {
			list = append(list, i)
		}
	}
	return list
}
