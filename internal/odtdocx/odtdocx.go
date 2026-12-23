// Package odtdocx turns OpenDocument text (.odt) into .docx for the printer:
// paragraphs, lists, tables, pages, pictures and the text of fields.
package odtdocx

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/odppptx"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// ErrPassword means the file is encrypted, so nothing can be read.
var ErrPassword = errors.New("odt: the file has a password")

// The bounds are variables so that a test can lower one and reach it with a
// small file; nothing else changes them.
var (
	maxWork  = 500_000 // blocks, cells and runs of the whole file
	maxNodes = 2_000_000
	maxDepth = 150
	maxOut   = 100 << 20 // bytes of the document, nested parts counted at each level
)

var (
	tabsIn   = regexp.MustCompile(`"TabsRelativeToIndent"[^>]*>\s*true`)
	endsHere = regexp.MustCompile(`"ContinuousEndnotes"[^>]*>\s*true`)
)

type masterPage struct {
	layout, next                    string
	header, headerLeft, headerFirst *node
	footer, footerLeft, footerFirst *node
}

// setup is what a master page gives a section of Word.
type setup struct {
	refs, size, cols string
	title            bool // the first page differs
	textW            float64
}

type doc struct {
	f    *ooxml.File
	out  *ooxml.Docx
	root *node // content.xml

	shapes  *odppptx.Shapes // outlines, read when the first one is asked for
	numbers map[*node]int   // what shapes calls them
	rids    map[string]string
	forms   map[string]*node // form controls by id

	work    int
	room    int // bytes that may still be written
	fonts   map[string]string
	styles  map[string]*style
	defs    map[string]*node
	layouts map[string]*node
	masters map[string]masterPage
	order   []string // master page names, in the order of the file
	tabsIn  bool     // tab stops count from the indent, not from the margin

	body    []string // blocks of w:body, in order
	cur     string   // master page in force
	open    string   // the columns of the part of the text that is open, or ""
	page    setup    // and what it gives
	sec     string   // the w:sectPr of the running section
	setups  map[string]setup
	brk     bool          // the next paragraph starts a page
	w       *bytes.Buffer // where blocks go: nil for the body
	textW   float64       // width of the text at this place
	stacked int           // rising number of the drawings

	lst      *listState // the open list, its level and whether its item still waits for the mark
	level    int
	marked   bool
	known    map[string]*listState // by style, and by "#" and id
	heads    *listState            // the outline
	pending  []seg                 // drawings that hang on the page, for the next paragraph
	notes    int
	endsHere bool   // the endnotes follow the text, and not on a page of their own
	endsPr   string // how they are numbered
}

// ToDocx gives the .docx of an .odt file.
func ToDocx(file []byte) (docx []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			docx, err = nil, ooxml.ErrBroken
		}
	}()
	return toDocx(file)
}

func toDocx(file []byte) ([]byte, error) {
	f, err := ooxml.Open(file)
	if err != nil {
		return nil, err
	}
	manifest, err := f.Part("META-INF/manifest.xml")
	if err != nil {
		return nil, err
	}
	if bytes.Contains(manifest, []byte("encryption-data")) {
		return nil, ErrPassword
	}
	d := &doc{
		f: f, out: &ooxml.Docx{}, work: maxWork, room: maxOut,
		fonts: map[string]string{}, styles: map[string]*style{}, defs: map[string]*node{},
		layouts: map[string]*node{}, masters: map[string]masterPage{},
		setups: map[string]setup{}, known: map[string]*listState{},
	}
	return d.convert()
}

func (d *doc) convert() ([]byte, error) {
	stylesData, err := d.f.Part("styles.xml")
	if err != nil {
		return nil, err
	}
	if root, err := parsePart(stylesData); err != nil {
		return nil, err
	} else if root != nil {
		d.readStyles(root)
	}
	contentData, err := d.f.Part("content.xml")
	if err != nil {
		return nil, err
	}
	root, err := parsePart(contentData)
	if err != nil {
		return nil, err
	}
	text := root.kid("body").kid("text")
	if text == nil {
		return nil, ooxml.ErrBroken
	}
	d.readStyles(root)
	d.root = root
	settings, _ := d.f.Part("settings.xml")
	d.tabsIn = tabsIn.Match(settings)
	d.endsHere = endsHere.Match(settings)
	name := ""
	if _, ok := d.masters["Standard"]; ok || len(d.order) == 0 {
		name = "Standard"
	} else {
		name = d.order[0]
	}
	if err := d.newPage(name, 0); err != nil {
		return nil, err
	}
	if err := d.blocks(text); err != nil {
		return nil, err
	}
	if err := d.finish(); err != nil {
		return nil, err
	}
	return d.out.Bytes(nil)
}

// tick counts the work of one block and stops a file that asks for too much.
func (d *doc) tick() error {
	d.work--
	if d.work < 0 || d.room < 0 {
		return ooxml.ErrTooBig
	}
	return nil
}

// blocks converts the children of a container that holds blocks.
func (d *doc) blocks(n *node) error {
	for _, k := range n.kids {
		if err := d.block(k); err != nil {
			return err
		}
	}
	return nil
}

func (d *doc) block(n *node) error {
	if err := d.tick(); err != nil {
		return err
	}
	switch n.name {
	case "#text":
		if strings.TrimSpace(n.text) != "" {
			return d.para(&node{name: "p", kids: []*node{n}})
		}
	case "p", "h":
		return d.para(n)
	case "list":
		return d.list(n)
	case "table":
		return d.table(n)
	case "section":
		return d.section(n)
	case "frame", "custom-shape", "rect", "ellipse", "circle", "line", "polyline", "polygon", "path", "connector", "g",
		"caption", "measure", "control":
		// shortcut: what hangs on a page prints on the first one; follow
		// text:anchor-page-number if people miss it elsewhere
		xml, err := d.frame(n, n)
		d.pending = append(d.pending, seg{kind: segXML, text: xml})
		return err
	case "tracked-changes", "forms", "annotation", "sequence-decls", "variable-decls", "user-field-decls",
		"dde-connection-decls", "table-of-content-source", "alphabetical-index-source", "illustration-index-source",
		"object-index-source", "user-index-source", "table-index-source", "bibliography-source":
		return nil
	default:
		return d.blocks(n)
	}
	return nil
}

// section writes a part of the text that may have columns of its own.
func (d *doc) section(n *node) error {
	if n.a("text:display") == "none" {
		return nil
	}
	props := d.merged("section", n.a("text:style-name"), false)
	cols, count := columns(props)
	if count < 2 || d.w != nil {
		return d.blocks(n)
	}
	d.split(cols)
	old, open := d.textW, d.open
	d.open = cols
	d.textW = max(d.textW/float64(count)-12, 20)
	err := d.blocks(n)
	d.textW, d.open = old, open
	d.split(d.page.cols)
	return err
}

// split goes on with other columns on the same page.
func (d *doc) split(cols string) {
	if len(d.body) == 0 {
		d.sec = d.page.xml(0, false, cols)
		return
	}
	d.close()
	next := d.page
	next.title = false
	d.sec = next.xml(0, true, cols)
}

// tinyPara keeps two tables apart, or ends a cell after one.
const tinyPara = `<w:p><w:pPr><w:spacing w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/></w:rPr></w:pPr></w:p>`

// write adds one block to the output: the body, or a part set apart.
func (d *doc) write(s string) {
	last := ""
	if d.w != nil {
		last = string(d.w.Bytes()[max(d.w.Len()-8, 0):])
	} else if len(d.body) > 0 {
		last = d.body[len(d.body)-1]
	}
	if strings.HasPrefix(s, "<w:tbl>") && strings.HasSuffix(last, "</w:tbl>") {
		s = tinyPara + s
	}
	d.room -= len(s)
	if d.w != nil {
		d.w.WriteString(s)
	} else {
		d.body = append(d.body, s)
	}
}

// apart converts the blocks of n on their own, for a cell, a box, a note or the
// edge of a page. There is always a paragraph at the end.
func (d *doc) apart(n *node, width float64) ([]byte, error) {
	var buf bytes.Buffer
	w, lst, level, marked, textW, pending := d.w, d.lst, d.level, d.marked, d.textW, d.pending
	d.w, d.lst, d.level, d.marked, d.textW, d.pending = &buf, nil, 0, false, max(width, 20), nil
	err := d.blocks(n)
	d.w, d.lst, d.level, d.marked, d.textW, d.pending = w, lst, level, marked, textW, pending
	switch {
	case buf.Len() == 0:
		buf.WriteString("<w:p/>")
	case bytes.HasSuffix(buf.Bytes(), []byte("</w:tbl>")):
		buf.WriteString(tinyPara)
	}
	return buf.Bytes(), err
}

// finish writes the endnotes, closes the last section and packs the body.
func (d *doc) finish() error {
	if len(d.pending) > 0 {
		if err := d.para(&node{name: "p"}); err != nil {
			return err
		}
	}
	if d.out.Endnotes.Len() > 0 && !d.endsHere {
		d.write(strings.Replace(tinyPara, "<w:pPr>", "<w:pPr><w:pageBreakBefore/>", 1))
	}
	if n := len(d.body); n == 0 || strings.HasSuffix(d.body[n-1], "</w:tbl>") {
		d.write(tinyPara)
	}
	if d.room < 0 {
		return ooxml.ErrTooBig
	}
	for _, s := range d.body {
		d.out.Body.WriteString(s)
	}
	d.out.Body.WriteString(d.sec)
	return nil
}

// newPage starts a page with a master page. number is its page number, or 0 to
// count on.
func (d *doc) newPage(name string, number int) error {
	if len(d.body) > 0 && name == d.cur && number == 0 {
		d.brk = true
		return nil
	}
	d.brk = false
	set, ok := d.setups[name]
	if !ok {
		var err error
		if set, err = d.setup(name); err != nil {
			return err
		}
		d.setups[name] = set
	}
	if len(d.body) > 0 && !d.fresh() {
		d.close()
	}
	d.cur, d.page, d.textW = name, set, set.textW
	d.sec = set.xml(number, false, cmp.Or(d.open, set.cols))
	return nil
}

// fresh says that nothing was written since the last section ended.
func (d *doc) fresh() bool { return strings.HasPrefix(d.body[len(d.body)-1], "<w:p><w:pPr><w:sectPr>") }

// close puts the setup of the running section into its last paragraph, which
// is where Word ends a section.
func (d *doc) close() {
	const start = "<w:p><w:pPr>"
	last := &d.body[len(d.body)-1]
	if !strings.HasPrefix(*last, start) || d.fresh() {
		d.write(tinyPara)
		last = &d.body[len(d.body)-1]
	}
	*last = start + d.sec + (*last)[len(start):]
}

// setup reads a master page: size, margins, columns, headers and footers.
func (d *doc) setup(name string) (set setup, err error) {
	m := d.masters[name]
	first := m
	// A page that another one follows, such as a cover, is the first page of its
	// section; the text goes on with the looks of the next.
	follows := false
	if next, ok := d.masters[m.next]; ok && m.next != name {
		m, follows = next, true
	}
	lay := d.layouts[m.layout]
	props := lay.kid("page-layout-properties")
	size := func(key string, def float64) float64 {
		if pt, ok := length(props.a(key)); ok && pt >= 0 {
			return min(pt, 1584) // as long as Word allows
		}
		return def
	}
	wide, high := max(size("fo:page-width", 595.3), 36), max(size("fo:page-height", 841.9), 36)
	all := size("fo:margin", 56.7)
	top, bottom := size("fo:margin-top", all), size("fo:margin-bottom", all)
	left, right := size("fo:margin-left", all), size("fo:margin-right", all)
	set.textW = max(wide-left-right, 20)
	set.title = follows || first.headerFirst != nil || first.footerFirst != nil
	head, foot := top, bottom
	// The header and the footer stand inside the text area; in Word they stand
	// in the margins.
	if m.header != nil {
		top += edgeHeight(lay.kid("header-style"))
	}
	if m.footer != nil {
		bottom += edgeHeight(lay.kid("footer-style"))
	}
	var refs strings.Builder
	edge := func(kind, typ string, n *node) {
		if n == nil || err != nil {
			return
		}
		var body []byte
		if body, err = d.apart(n, set.textW); err != nil {
			return
		}
		add := d.out.Header
		if kind == "footer" {
			add = d.out.Footer
		}
		refs.WriteString(`<w:` + kind + `Reference w:type="` + typ + `" r:id="` + add(body) + `"/>`)
	}
	edge("header", "default", m.header)
	edge("footer", "default", m.footer)
	if d.out.EvenOdd {
		edge("header", "even", cmp.Or(m.headerLeft, m.header))
		edge("footer", "even", cmp.Or(m.footerLeft, m.footer))
	}
	if set.title {
		edge("header", "first", cmp.Or(first.headerFirst, first.header))
		edge("footer", "first", cmp.Or(first.footerFirst, first.footer))
	}
	set.refs = refs.String()
	orient := ""
	if wide > high {
		orient = ` w:orient="landscape"`
	}
	set.size = d.endsPr + fmt.Sprintf(`<w:pgSz w:w="%d" w:h="%d"%s/><w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="0"/>`,
		twips(wide), twips(high), orient, twips(top), twips(right), twips(bottom), twips(left), twips(head), twips(foot))
	if f := map[string]string{"i": "lowerRoman", "I": "upperRoman", "a": "lowerLetter", "A": "upperLetter"}[props.a("style:num-format")]; f != "" {
		set.size += `<w:pgNumType w:fmt="` + f + `"/>`
	}
	var count int
	if set.cols, count = columns(props); count > 1 {
		set.textW = max(set.textW/float64(count)-12, 20)
	}
	return set, err
}

// xml writes the w:sectPr.
func (s setup) xml(number int, onSamePage bool, cols string) string {
	out := "<w:sectPr>" + s.refs
	if onSamePage {
		out += `<w:type w:val="continuous"/>`
	}
	size := s.size
	if number > 0 {
		start := ` w:start="` + strconv.Itoa(number) + `"/>`
		if i := strings.Index(size, "<w:pgNumType"); i >= 0 {
			size = strings.TrimSuffix(size, "/>") + start
		} else {
			size += "<w:pgNumType" + start
		}
	}
	out += size + cols
	if s.title {
		out += "<w:titlePg/>"
	}
	return out + "</w:sectPr>"
}

// columns reads style:columns.
func columns(props *node) (string, int) {
	cols := props.kid("columns")
	n := min(num(cols.a("fo:column-count"), 1), 40)
	if n < 2 {
		return "", 1
	}
	gap, ok := length(cols.a("fo:column-gap"))
	if !ok {
		// The gap may be given by the indents of the columns.
		for _, c := range cols.kidsOf("column") {
			for _, key := range [2]string{"fo:start-indent", "fo:end-indent"} {
				pt, _ := length(c.a(key))
				gap = max(gap, 2*pt)
			}
		}
	}
	line := ""
	if cols.kid("column-sep") != nil {
		line = ` w:sep="1"`
	}
	return fmt.Sprintf(`<w:cols w:num="%d" w:space="%d"%s/>`, n, max(twips(gap), 0), line), n
}

// edgeHeight gives the height of a header or a footer with the gap to the text.
func edgeHeight(style *node) float64 {
	props := style.kid("header-footer-properties")
	for _, key := range [2]string{"svg:height", "fo:min-height"} {
		if pt, ok := length(props.a(key)); ok && pt > 0 {
			return min(pt, 700)
		}
	}
	return 0
}
