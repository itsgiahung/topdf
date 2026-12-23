// Package odsxlsx turns a .ods workbook into a .xlsx one: the sheets, their
// looks, their values and the way they print.
package odsxlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"unicode"

	"github.com/itsgiahung/topdf/internal/odppptx"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// ErrPassword means the file has a password.
var ErrPassword = errors.New("ods: the file has a password")

const (
	xmlHead   = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	maxOutput = 256 << 20
)

// esc makes a string safe in XML; see ooxml.Escape.
func esc(s string) string { return ooxml.Escape(s) }

// ToXlsx converts a workbook. A damaged file gives ooxml.ErrBroken, a file that
// asks for more than a print job may take gives ooxml.ErrTooBig, and an
// encrypted file gives ErrPassword.
func ToXlsx(ods []byte) (xlsx []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			xlsx, err = nil, ooxml.ErrBroken
			if e, ok := r.(error); ok && errors.Is(e, ooxml.ErrTooBig) {
				err = ooxml.ErrTooBig
			}
		}
	}()
	b, err := open(ods)
	if err != nil {
		return nil, err
	}
	return b.write()
}

// open reads the parts of the file into a book, without writing anything.
func open(ods []byte) (*book, error) {
	f, err := ooxml.Open(ods)
	if err != nil {
		return nil, err
	}
	if m, err := f.Part("META-INF/manifest.xml"); err == nil && bytes.Contains(m, []byte("encryption-data")) {
		return nil, ErrPassword
	}
	b := newBook(f)
	st, err := parse(f, "styles.xml", &b.nodes)
	if err != nil {
		return nil, err
	}
	b.readStyles(st)
	content, err := parse(f, "content.xml", &b.nodes)
	if err != nil {
		return nil, err
	}
	if content == nil {
		return nil, ooxml.ErrBroken
	}
	b.readStyles(content.kid("automatic-styles"))
	b.base = *b.defaultProps()
	b.xf.fontID(b.base.font) // the first font of styles.xml is the default one
	body := content.kid("body", "spreadsheet")
	if body == nil {
		return nil, ooxml.ErrBroken
	}
	var count func(n *el)
	count = func(n *el) {
		for _, k := range n.kids {
			if odppptx.Drawn(k.name) {
				b.numbers[k] = len(b.numbers)
			} else {
				count(k)
			}
		}
	}
	count(content.kid("body"))
	for _, tbl := range body.all("table") {
		b.sheets = append(b.sheets, b.readSheet(tbl))
	}
	return b, nil
}

// defaultProps gives the look of a cell with no style of its own.
func (b *book) defaultProps() *props {
	p := &props{}
	if ds := b.defs["table-cell"]; ds != nil {
		b.applyCell(p, ds)
		p.wrap = false // LibreOffice writes that here, and does not mean it
	}
	if p.font.name == "" {
		p.font.name = "Liberation Sans"
	}
	if p.font.size == 0 {
		p.font.size = 10
	}
	return p
}

// zipBytes packs the parts, in the order they are given.
func zipBytes(names []string, parts map[string]string) ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	size := 0
	for _, n := range names {
		data := parts[n]
		if size += len(data); size > maxOutput {
			return nil, ooxml.ErrTooBig
		}
		w, err := z.Create(n)
		if err != nil {
			return nil, ooxml.ErrBroken
		}
		if _, err := io.WriteString(w, data); err != nil {
			return nil, ooxml.ErrBroken
		}
	}
	if err := z.Close(); err != nil {
		return nil, ooxml.ErrBroken
	}
	return out.Bytes(), nil
}

// papers are the page sizes that the reader of this project knows, in points,
// standing upright.
var papers = map[int][2]float64{
	1: {612, 792}, 5: {612, 1008}, 8: {842.25, 1190.55}, 9: {595.5, 842.25}, 11: {420, 595.5},
	12: {728.5, 1031.9}, 13: {516, 728.5}, 14: {612, 936}, 15: {609.5, 779.5}, 16: {720, 1008},
	17: {792, 1224}, 27: {623.6, 866.1}, 28: {649.1, 918.4},
}

// nearestPaper gives the page size that is closest to a size in inches.
func nearestPaper(w, h float64) int {
	wd, ht := w*72, h*72
	if wd > ht {
		wd, ht = ht, wd
	}
	best, bestD := 9, 1e9
	for id, p := range papers {
		d := abs(p[0]-wd) + abs(p[1]-ht)
		if d < bestD {
			best, bestD = id, d
		}
	}
	return best
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// readPageSetup reads the page style of a sheet and its headers and footers.
func (b *book) readPageSetup(s *sheet, tbl *el) {
	m := b.masterOf(tbl.attr("style-name"))
	if m == nil {
		return
	}
	if layout := b.layouts[m.attr("page-layout-name")]; layout != nil {
		b.readLayout(s, layout)
	}
	b.readHF(s, m)
	// Here a header stands between the margin and the cells; in Excel it stands
	// in the margin.
	p := &s.setup
	p.header, p.footer = p.margins[2], p.margins[3]
	if h := m.kid("header"); h != nil && h.attr("display") != "false" {
		p.margins[2] += p.headRoom
	}
	if f := m.kid("footer"); f != nil && f.attr("display") != "false" {
		p.margins[3] += p.footRoom
	}
}

func (b *book) readLayout(s *sheet, layout *el) {
	p := &s.setup
	pp := layout.kid("page-layout-properties")
	if pp != nil {
		if w, ok := inch(pp.attr("page-width")); ok {
			if h, ok := inch(pp.attr("page-height")); ok && w > 0 && h > 0 {
				p.paper = nearestPaper(w, h)
				p.land = pp.attr("print-orientation") == "landscape" || w > h
			}
		}
		for i, name := range [4]string{"margin-left", "margin-right", "margin-top", "margin-bottom"} {
			if v, ok := inch(pp.attr(name)); ok && v >= 0 && v < 10 {
				p.margins[i] = v
			}
		}
		switch {
		case pp.has("scale-to-X") || pp.has("scale-to-Y"):
			p.fit = true
			p.fitW = max(pp.intAttr("scale-to-X", 0), 0)
			p.fitH = max(pp.intAttr("scale-to-Y", 0), 0)
		case pp.has("scale-to-pages"):
			p.fit = true
			p.fitW, p.fitH = 1, max(1, pp.intAttr("scale-to-pages", 1))
		case pp.has("scale-to"):
			if n := percent(pp.attr("scale-to")); n > 0 {
				p.scale = n
			}
		}
		for _, tok := range strings.Fields(pp.attr("print")) {
			switch tok {
			case "grid":
				p.grid = true
			case "headers":
				p.heads = true
			}
		}
		switch pp.attr("table-centering") {
		case "horizontal":
			p.hCenter = true
		case "both":
			p.hCenter, p.vCenter = true, true
		}
		if pp.attr("print-page-order") == "ltr" {
			p.order = "overThenDown"
		}
		if v := pp.attr("first-page-number"); v != "" && v != "continue" && v != "auto" {
			if n, ok := num(v); ok && n > 0 && n < 1e6 {
				p.first = int(n)
			}
		}
	}
	if hs := layout.kid("header-style", "header-footer-properties"); hs != nil {
		p.headRoom = roomOf(hs)
	}
	if fs := layout.kid("footer-style", "header-footer-properties"); fs != nil {
		p.footRoom = roomOf(fs)
	}
}

// roomOf gives the height of a header or a footer, its gap to the cells included.
func roomOf(hf *el) float64 {
	for _, name := range [2]string{"height", "min-height"} {
		if v, ok := inch(hf.attr(name)); ok && v > 0 {
			return min(v, 8)
		}
	}
	return 0
}

// percent reads a percentage attribute as a whole number.
func percent(s string) int {
	v, ok := num(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if !ok || v <= 0 || v > 1000 {
		return 0
	}
	return int(v + .5)
}

// readAreas reads the print ranges of a table.
func (b *book) readAreas(s *sheet, tbl *el) {
	for _, tok := range rangeList(tbl.attr("print-ranges")) {
		a, z := odppptx.SplitRange(tok)
		r0, c0, ok1 := odppptx.CellRef(odppptx.AfterDot(a))
		r1, c1, ok2 := odppptx.CellRef(odppptx.AfterDot(z))
		if ok1 && ok2 && r1 >= r0 && c1 >= c0 {
			s.area = append(s.area, rect{r0, c0, r1, c1})
		}
		if len(s.area) >= 100 {
			return
		}
	}
}

// readHF reads the headers and footers of a master page.
func (b *book) readHF(s *sheet, m *el) {
	h := &s.hf
	h.oddH, h.oddF = b.hfCode(m.kid("header")), b.hfCode(m.kid("footer"))
	h.evenH, h.evenF = b.hfCode(m.kid("header-left")), b.hfCode(m.kid("footer-left"))
	h.firstH, h.firstF = b.hfCode(m.kid("header-first")), b.hfCode(m.kid("footer-first"))
	h.even = h.evenH != "" || h.evenF != ""
	h.first = h.firstH != "" || h.firstF != ""
}

// hfCode writes one header or footer as Excel's &L&C&R codes.
func (b *book) hfCode(e *el) string {
	if e == nil || e.attr("display") == "false" {
		return ""
	}
	var parts [3]string
	regions := [3]string{"region-left", "region-center", "region-right"}
	found := false
	for i, name := range regions {
		if r := e.kid(name); r != nil {
			found = true
			parts[i] = hfText(r)
		}
	}
	if !found {
		parts[1] = hfText(e) // a plain paragraph sits in the middle
	}
	var out strings.Builder
	for i, mark := range [3]string{"&L", "&C", "&R"} {
		if parts[i] != "" {
			out.WriteString(mark + parts[i])
		}
	}
	return out.String()
}

// hfText reads the text of a header part, with Excel's fields for the values
// that the file gives fields for.
func hfText(e *el) string {
	var b strings.Builder
	var walk func(n *el, depth int)
	walk = func(n *el, depth int) {
		if depth > 20 {
			return
		}
		for _, k := range n.kids {
			switch k.name {
			case "#text":
				b.WriteString(strings.ReplaceAll(k.text, "&", "&&"))
			case "s":
				b.WriteString(" ")
			case "tab":
				b.WriteString(" ")
			case "line-break":
				b.WriteString("\n")
			case "p":
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				walk(k, depth+1)
			case "page-number":
				b.WriteString("&P")
			case "page-count":
				b.WriteString("&N")
			case "sheet-name":
				b.WriteString("&A")
			case "date":
				b.WriteString("&D")
			case "time":
				b.WriteString("&T")
			case "file-name":
				b.WriteString("&F")
			case "span", "a":
				walk(k, depth+1)
			}
		}
	}
	walk(e, 0)
	return strings.TrimSpace(b.String())
}

// rangeList splits a list of ranges at the spaces outside the quotes of a table
// name.
func rangeList(list string) []string {
	quoted := false
	return strings.FieldsFunc(list, func(r rune) bool {
		if r == '\'' {
			quoted = !quoted
		}
		return !quoted && unicode.IsSpace(r)
	})
}
