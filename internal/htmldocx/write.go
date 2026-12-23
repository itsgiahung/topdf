package htmldocx

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// writer turns the elements of a page into paragraphs, one at a time.
type writer struct {
	out, runs strings.Builder
	css       map[string][]cssRule // by the last word of the selector
	items     map[*html.Node]int   // the last number of a list
	room      *int                 // bytes that may still be written
	width     float64              // of the text, in points

	first  style   // of the first run of the open paragraph
	left   float64 // indent of the blocks around
	gap    float64 // space before the next paragraph
	began  bool    // a paragraph or a table stands before
	space  bool    // the last run ends with a space
	broken int     // where a line break that nothing follows yet stands, plus 1
	marker string  // of the list item that begins
	fresh  bool    // the next paragraph begins a page
}

const none = `<w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/></w:pPr>`

var skipped = map[string]bool{"head": true, "script": true, "style": true, "template": true, "title": true,
	"noscript": true, "svg": true, "object": true, "iframe": true, "select": true}

var blocks = map[string]bool{"html": true, "body": true, "p": true, "div": true, "section": true, "article": true,
	"main": true, "header": true, "footer": true, "nav": true, "aside": true, "address": true, "blockquote": true,
	"center": true, "pre": true, "ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true, "form": true,
	"fieldset": true, "figure": true, "figcaption": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true}

var headings = map[string]float64{"h1": 24, "h2": 18, "h3": 13.5, "h4": 12, "h5": 10, "h6": 7.5}

func (w *writer) kids(n *html.Node, st style) {
	for k := n.FirstChild; k != nil && *w.room > 0; k = k.NextSibling {
		w.node(k, st)
	}
}

func (w *writer) node(n *html.Node, st style) {
	switch n.Type {
	case html.TextNode:
		w.text(n.Data, st)
		return
	case html.DocumentNode:
		w.kids(n, st)
		return
	case html.ElementNode:
	default:
		return
	}
	tag := n.Data
	if skipped[tag] {
		return
	}
	var b box
	size := st.size
	tagStyle(tag, n, &st, &b)
	st.decls(w.found(n), size, w.width, &b)
	if b.hidden {
		return
	}
	if (tag == "p" || headings[tag] > 0) && (b.ownTop || b.ownBottom) {
		w.spanMargins(n, st, &b)
	}
	w.fresh = w.fresh || b.before
	switch {
	case tag == "br":
		if !b.before {
			w.lineBreak(st)
		}
	case tag == "img":
		// shortcut: pictures are not drawn, only their text; Word's own files do not come this way.
		if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
			w.text("["+alt+"]", st)
		}
	case tag == "hr":
		w.flush()
		w.put(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="4" w:space="1" w:color="auto"/></w:pBdr></w:pPr></w:p>`)
	case tag == "table":
		w.flush()
		w.table(n, st, b)
	case blocks[tag]:
		w.flush()
		w.gap = max(w.gap, b.top)
		outer := w.left
		w.left += b.left
		if tag == "li" && !b.plain {
			w.marker = w.sign(n)
		}
		w.kids(n, st)
		w.flush()
		w.marker = ""
		w.left, w.gap = outer, max(w.gap, b.bottom)
	default:
		w.kids(n, st)
	}
	w.fresh = w.fresh || b.after
}

// spanMargins does as Word: the margins of the first span that has some take
// the place of those the page gives the paragraph.
func (w *writer) spanMargins(n *html.Node, st style, b *box) bool {
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		if k.Type != html.ElementNode {
			continue
		}
		if k.Data == "span" {
			var in box
			look := st
			look.decls(w.found(k), st.size, w.width, &in)
			if in.ownTop || in.ownBottom {
				if b.ownTop && in.ownTop {
					b.top = in.top
				}
				if b.ownBottom && in.ownBottom {
					b.bottom = in.bottom
				}
				return true
			}
		}
		if w.spanMargins(k, st, b) {
			return true
		}
	}
	return false
}

// sign is what stands before an item of a list.
func (w *writer) sign(li *html.Node) string {
	list := li.Parent
	if list == nil || list.Data != "ol" {
		return "•"
	}
	n, known := w.items[list]
	if v, err := strconv.Atoi(attr(list, "start")); !known && err == nil {
		n = v - 1
	}
	n++
	w.items[list] = n
	if kind := attr(list, "type"); (kind == "a" || kind == "A") && n > 0 && n <= 26 {
		return string(rune(kind[0])+rune(n-1)) + "."
	}
	return strconv.Itoa(n) + "." // shortcut: Roman numbers are written as usual ones
}

func (w *writer) text(s string, st style) {
	if st.pre {
		for i, line := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
			if i > 0 {
				w.lineBreak(st)
			}
			w.run(line, st)
		}
		return
	}
	var b strings.Builder
	after := w.space || w.runs.Len() == 0 || w.broken > 0
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			if after {
				continue
			}
			r = ' '
		}
		after = r == ' '
		b.WriteRune(r)
	}
	if b.Len() > 0 {
		w.run(b.String(), st)
		w.space = after
	}
}

func (w *writer) run(s string, st style) {
	if s == "" {
		return
	}
	w.start(st)
	w.broken = 0
	w.runs.WriteString(`<w:r>` + st.xml() + `<w:t xml:space="preserve">` + ooxml.Escape(s) + `</w:t></w:r>`)
}

func (w *writer) lineBreak(st style) {
	w.start(st)
	w.broken, w.space = w.runs.Len()+1, false
	w.runs.WriteString(`<w:r>` + st.xml() + `<w:br/></w:r>`)
}

func (w *writer) start(st style) {
	if w.runs.Len() == 0 {
		w.first = st
	}
}

// flush ends the open paragraph. A last line break ends the line that the end
// of the paragraph ends anyway.
func (w *writer) flush() {
	runs, st := w.runs.String(), w.first
	if w.broken > 0 {
		runs = runs[:w.broken-1]
	} else if runs == "" {
		return
	}
	w.runs.Reset()
	w.broken, w.space = 0, false

	var p strings.Builder
	p.WriteString(`<w:p><w:pPr>`)
	if w.fresh {
		p.WriteString(`<w:pageBreakBefore/>`)
		w.fresh = false
	}
	if st.back != "" && st.wide {
		p.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + st.back + `"/>`)
	}
	hang := ""
	if w.marker != "" {
		p.WriteString(`<w:tabs><w:tab w:val="left" w:pos="` + twips(w.left) + `"/></w:tabs>`)
		hang = ` w:hanging="360"`
		runs = `<w:r>` + st.xml() + `<w:t>` + w.marker + `</w:t></w:r><w:r><w:tab/></w:r>` + runs
		w.marker = ""
	} else if st.indent > 0 {
		hang = ` w:firstLine="` + twips(st.indent) + `"`
	} else if st.indent < 0 {
		hang = ` w:hanging="` + twips(-st.indent) + `"`
	}
	if !w.began { // the space above the first paragraph is the margin's
		w.gap = 0
	}
	p.WriteString(`<w:spacing w:before="` + twips(w.gap) + `" w:after="0" ` + st.lines() + `/>`)
	p.WriteString(`<w:ind w:left="` + twips(w.left) + `"` + hang + `/>`)
	if st.align != "" {
		p.WriteString(`<w:jc w:val="` + st.align + `"/>`)
	}
	p.WriteString(st.xml() + `</w:pPr>` + runs + `</w:p>`)
	w.put(p.String())
	w.gap = 0
}

func (w *writer) put(xml string) {
	if *w.room -= len(xml); *w.room > 0 {
		w.out.WriteString(xml)
	}
	w.began = true
}

type cell struct {
	n          *html.Node // nil under a cell that reaches down
	cols, rows int
	st         style
	b          box
}

const maxCols = 63 // Word's own

func (w *writer) table(n *html.Node, st style, b box) {
	st.back, st.wide = "", false
	grid := attr(n, "border") != "" && attr(n, "border") != "0"
	var rows [][]cell
	widths := make([]float64, 0, 8)
	down := map[int]cell{} // cells from above, by their first column
	for _, tr := range rowsOf(n) {
		rowStyle, rowBox := st, box{}
		tagStyle("tr", tr, &rowStyle, &rowBox)
		rowStyle.decls(w.found(tr), st.size, w.width, &rowBox)
		if rowBox.hidden {
			continue
		}
		var row []cell
		at := 0
		above := func() {
			for down[at].rows > 0 {
				c := down[at]
				c.rows--
				down[at] = c
				row = append(row, cell{cols: c.cols, b: c.b})
				at += c.cols
			}
		}
		for td := tr.FirstChild; td != nil; td = td.NextSibling {
			if td.Type != html.ElementNode || td.Data != "td" && td.Data != "th" {
				continue
			}
			above()
			c := cell{n: td, cols: count(td, "colspan"), rows: count(td, "rowspan"), st: rowStyle, b: box{back: rowBox.back}}
			if c.cols = min(c.cols, maxCols-at); c.cols < 1 {
				break
			}
			tagStyle(td.Data, td, &c.st, &c.b)
			c.st.decls(w.found(td), rowStyle.size, w.width, &c.b)
			c.st.back, c.st.wide = "", false
			if c.rows > 1 {
				down[at] = cell{cols: c.cols, rows: c.rows - 1, b: c.b}
			}
			for len(widths) < at+c.cols {
				widths = append(widths, 0)
			}
			if c.cols == 1 && c.b.width > 0 && widths[at] == 0 {
				widths[at] = c.b.width
			}
			row = append(row, c)
			at += c.cols
		}
		above()
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return
	}
	share(widths, b.width, w.width-w.left)

	var t strings.Builder
	t.WriteString(`<w:tbl><w:tblPr>`)
	if b.width > 0 {
		t.WriteString(`<w:tblW w:w="` + twips(sum(widths)) + `" w:type="dxa"/>`)
	} else {
		t.WriteString(`<w:tblW w:w="0" w:type="auto"/>`)
	}
	if b.centre || st.align == "center" && attr(n, "align") == "center" {
		t.WriteString(`<w:jc w:val="center"/>`)
	} else if w.left > 0 {
		t.WriteString(`<w:tblInd w:w="` + twips(w.left) + `" w:type="dxa"/>`)
	}
	if grid {
		t.WriteString(`<w:tblBorders>`)
		for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
			t.WriteString(`<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="auto"/>`)
		}
		t.WriteString(`</w:tblBorders>`)
	}
	t.WriteString(`<w:tblCellMar><w:left w:w="80" w:type="dxa"/><w:right w:w="80" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for _, v := range widths {
		t.WriteString(`<w:gridCol w:w="` + twips(v) + `"/>`)
	}
	t.WriteString(`</w:tblGrid>`)
	*w.room -= t.Len()
	for _, row := range rows {
		t.WriteString(`<w:tr>`)
		at := 0
		for _, c := range row {
			if *w.room <= 0 {
				return
			}
			end := min(at+c.cols, len(widths))
			was := t.Len()
			t.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + twips(sum(widths[at:end])) + `" w:type="dxa"/>`)
			if c.cols > 1 {
				t.WriteString(`<w:gridSpan w:val="` + strconv.Itoa(c.cols) + `"/>`)
			}
			if c.n == nil {
				t.WriteString(`<w:vMerge/>`)
			} else if c.rows > 1 {
				t.WriteString(`<w:vMerge w:val="restart"/>`)
			}
			t.WriteString(c.b.borders())
			if c.b.back != "" {
				t.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + c.b.back + `"/>`)
			}
			t.WriteString(`<w:vAlign w:val="` + c.b.vertical() + `"/></w:tcPr>`)
			*w.room -= t.Len() - was
			in := &writer{css: w.css, items: w.items, room: w.room, width: max(10, sum(widths[at:end])-8)}
			if c.n != nil {
				in.kids(c.n, c.st)
				in.flush()
			}
			t.WriteString(in.out.String())
			if text := in.out.String(); !strings.HasSuffix(text, `</w:p>`) { // a cell ends with a paragraph
				empty := `<w:p/>`
				if text != "" {
					empty = `<w:p>` + none + `</w:p>`
				}
				t.WriteString(empty)
			}
			t.WriteString(`</w:tc>`)
			at = end
		}
		t.WriteString(`</w:tr>`)
	}
	t.WriteString(`</w:tbl>`)
	w.out.WriteString(t.String() + `<w:p>` + none + `</w:p>`) // or two tables would become one
	w.began, w.gap = true, max(0, b.bottom)
}

// rowsOf gives the rows of a table without those of the tables inside it.
func rowsOf(n *html.Node) (out []*html.Node) {
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		switch k.Data {
		case "tr":
			out = append(out, k)
		case "thead", "tbody", "tfoot":
			out = append(out, rowsOf(k)...)
		}
	}
	return out
}

func count(n *html.Node, name string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(attr(n, name)))
	return max(1, min(v, 1000))
}

// share gives the columns without a width what the others leave, and shrinks
// all of them to the page.
func share(widths []float64, table, page float64) {
	page = max(page, 36)
	total := page
	if table > 0 {
		total = min(table, page)
	}
	open, used := 0, 0.0
	for _, v := range widths {
		used += v
		if v == 0 {
			open++
		}
	}
	for i, v := range widths {
		if v == 0 {
			widths[i] = max(total-used, 20*float64(open)) / float64(open)
		}
	}
	if all := sum(widths); all > page || table > 0 {
		for i := range widths {
			widths[i] *= total / all
		}
	}
}

func sum(v []float64) (out float64) {
	for _, x := range v {
		out += x
	}
	return out
}

func twips(points float64) string {
	return strconv.Itoa(int(math.Round(max(-1500, min(points, 1500)) * 20)))
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name && a.Namespace == "" {
			return a.Val
		}
	}
	return ""
}
