// Package xlsxdocx turns .xlsx into .docx. It breaks the pages itself, as a
// spreadsheet program does: every printed page becomes a Word section with one
// table of fixed size. Text that leaves its cell, turned text, headers and
// drawings lie over the table at places worked out here.
package xlsxdocx

import (
	"bytes"
	"errors"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// ErrPassword means the file can only be opened with a password.
var ErrPassword = errors.New("xlsx: the file has a password")

// What goes over these limits is left out; the rest still prints.
const (
	maxPages  = 1000
	maxCells  = 400_000  // written to all documents
	partCells = 12_000   // for one document, unless a single page has more
	pageCells = 40_000   // more, and the PDF program runs out of memory
	maxOutput = 24 << 20 // bytes of one document
	maxSheets = 256
	maxCol    = 16384
	maxRow    = 1 << 20
	maxText   = 32767 // characters in a cell, as Excel has it
)

// ToDocx converts a workbook: a big one into several documents, whose pages
// follow one another. paper is Excel's number of the size for sheets that name
// none: 9 is A4, 1 is Letter. saving leaves out the pages that Excel prints with
// nothing on them. A damaged file gives ooxml.ErrBroken.
func ToDocx(file []byte, paper int64, saving bool) (docx [][]byte, err error) {
	defer func() {
		if recover() != nil {
			docx, err = nil, ooxml.ErrBroken
		}
	}()
	if bytes.HasPrefix(file, []byte("\xd0\xcf\x11\xe0")) {
		return nil, ErrPassword
	}
	f, err := ooxml.Open(file)
	if err != nil {
		return nil, err
	}
	b := &book{f: f, paper: paper, saving: saving, fonts: &measurer{room: 50_000_000}, work: 20_000_000}
	if err := b.open(); err != nil {
		return nil, err
	}
	return b.print()
}

type book struct {
	f      *ooxml.File
	theme  *ooxml.Theme
	st     *styles
	shared [][]run
	sheets []*sheet
	fonts  *measurer
	digit  float64 // width of a digit in the usual font, points
	doc    ooxml.Docx
	cells  int // written to doc
	before int // written to the documents before it
	work   int // cells that conditional formats may still look at
	layer  int // of the last thing drawn over a page
	d1904  bool
	paper  int64 // for sheets that name none
	saving bool  // no blank pages
}

func (b *book) open() error {
	root, err := b.f.XML("xl/workbook.xml")
	if err != nil {
		return err
	}
	if root == nil {
		return ooxml.ErrBroken
	}
	rels, err := b.f.Rels("xl/workbook.xml")
	if err != nil {
		return err
	}
	themePart := "xl/theme/theme1.xml"
	for _, r := range rels {
		if r.Type == "theme" {
			themePart = r.Target
		}
	}
	if b.theme, err = ooxml.ReadTheme(b.f, themePart); err != nil {
		return err
	}
	look, err := b.f.XML("xl/styles.xml")
	if err != nil {
		return err
	}
	b.st = readStyles(look, b.theme)
	b.st.saving = b.saving
	b.start()
	b.digit = b.fonts.digit(b.st.fontAt(0))
	strs, err := b.f.XML("xl/sharedStrings.xml")
	if err != nil {
		return err
	}
	for _, si := range strs.All("si") {
		b.shared = append(b.shared, b.readRuns(si))
	}
	b.d1904 = root.Kid("workbookPr").Bool("date1904", false)
	areas, titles := map[int64]string{}, map[int64]string{}
	for _, d := range root.Kid("definedNames").All("definedName") {
		switch strings.ToLower(d.Attr("name")) {
		case "_xlnm.print_area":
			areas[d.Int("localSheetId", -1)] = d.Text
		case "_xlnm.print_titles":
			titles[d.Int("localSheetId", -1)] = d.Text
		}
	}
	for i, n := range root.Kid("sheets").All("sheet") {
		if state := n.Attr("state"); state != "" && state != "visible" {
			continue
		}
		rel := rels[n.RID("id")]
		if rel.Target == "" || len(b.sheets) == maxSheets {
			continue
		}
		s, err := b.readSheet(rel, areas[int64(i)], titles[int64(i)])
		if err != nil {
			return err
		}
		if s != nil {
			s.name = n.Attr("name")
			b.sheets = append(b.sheets, s)
		}
	}
	return nil
}

// print lays out all pages before it writes any, because a header may tell how
// many there are.
func (b *book) print() (out [][]byte, err error) {
	var pages []*page
	number := 1
	for _, s := range b.sheets {
		if s.firstPage > 0 {
			number = s.firstPage
		}
		for i, p := range s.pages(maxPages - len(pages)) {
			p.number, p.first = number, i == 0
			number++
			pages = append(pages, p)
		}
	}
	if len(pages) == 0 { // a blank sheet of paper, as for any empty document
		s := &sheet{b: b, setup: usualSetup()}
		pages = append(pages, &page{s: s, scale: 1, left: s.margin[0], top: s.margin[2]})
	}
	size := 0 // cells of the document, before empty ones are put together
	for i, p := range pages {
		size += len(p.rows) * len(p.cols)
		last := i == len(pages)-1 || size+len(pages[i+1].rows)*len(pages[i+1].cols) > partCells
		p.write(len(pages), last)
		if !last {
			continue
		}
		part, err := b.doc.Bytes(nil)
		if err != nil {
			return nil, err
		}
		out = append(out, part)
		b.before += b.cells
		if size, b.cells = 0, 0; b.before >= maxCells {
			break
		}
		b.start()
	}
	return out, nil
}

// start begins a document.
func (b *book) start() {
	b.doc = ooxml.Docx{}
	for _, f := range b.st.fonts {
		b.doc.Font(f.name, f.family)
	}
}

// full tells that the document has as many cells as it may have.
func (b *book) full() bool {
	return b.cells >= pageCells || b.before+b.cells >= maxCells || b.doc.Body.Len() > maxOutput
}

// rects reads the cell ranges of a defined name or of an sqref: names of sheets
// are left out, and whole rows or columns get the ends of the sheet.
func rects(s string) (out []rect) {
	quoted := false
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		if r == '\'' {
			quoted = !quoted
		}
		return !quoted && (r == ',' || r == ' ')
	}) {
		part = strings.ReplaceAll(part[strings.LastIndexByte(part, '!')+1:], "$", "")
		from, to, two := strings.Cut(part, ":")
		if !two {
			to = from
		}
		c0, r0, ok0 := cellName(from)
		c1, r1, ok1 := cellName(to)
		if !ok0 || !ok1 || (c0 == 0) != (c1 == 0) || (r0 == 0) != (r1 == 0) {
			continue
		}
		if c0 == 0 {
			c0, c1 = 1, maxCol
		}
		if r0 == 0 {
			r0, r1 = 1, maxRow
		}
		out = append(out, rect{min(r0, r1), min(c0, c1), max(r0, r1), max(c0, c1)})
	}
	return out
}

// cellName reads "AB12"; a column or a row alone gives 0 for the other.
func cellName(s string) (col, row int, ok bool) {
	i := 0
	for ; i < len(s) && s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z'; i++ {
		if col = col*26 + int(s[i]|0x20-'a') + 1; col > maxCol {
			return 0, 0, false
		}
	}
	for j := i; j < len(s); j++ {
		if s[j] < '0' || s[j] > '9' {
			return 0, 0, false
		}
		if row = row*10 + int(s[j]-'0'); row > maxRow {
			return 0, 0, false
		}
	}
	return col, row, col > 0 || row > 0
}

func colName(c int) string {
	var out []byte
	for ; c > 0; c = (c - 1) / 26 {
		out = append(out, byte('A'+(c-1)%26))
	}
	slices.Reverse(out)
	return string(out)
}
