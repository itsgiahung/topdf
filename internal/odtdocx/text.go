package odtdocx

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

const (
	segText = iota
	segTab
	segBreak
	segField
	segXML
)

type seg struct {
	kind int
	text string // literal text, the stored value of a field, or ready XML
	raw  bool   // keeps its spaces
	cp   *chp
}

// para writes one paragraph.
func (d *doc) para(n *node) error {
	if err := d.tick(); err != nil {
		return err
	}
	p, base := d.paraProps(n)
	if d.w == nil {
		switch {
		case p.master != "":
			if err := d.newPage(p.master, p.pageNum); err != nil {
				return err
			}
			p.brkPage = false
		case p.brkPage && p.pageNum > 0:
			if err := d.newPage(d.cur, p.pageNum); err != nil {
				return err
			}
			p.brkPage = false
		case len(d.body) == 0:
			p.brkPage = false
		}
	} else {
		p.brkPage = false // no page ends inside a cell or a box
	}
	p.brkPage = p.brkPage || d.brk
	d.brk = false
	lab := d.label(n)
	if lab != nil {
		if lab.add {
			p.left += lab.left
			p.first += lab.first
		} else if !d.ownIndent(n) {
			p.left, p.first = lab.left, lab.first
		}
	}
	if d.tabsIn {
		for i := range p.tabs {
			p.tabs[i].pos += p.left
		}
	}
	segs := d.pending
	d.pending = nil
	if lab != nil && lab.text != "" {
		c := d.runProps(base, lab.style)
		d.applyTP(c, lab.looks)
		segs = append(segs, seg{text: lab.text, raw: true, cp: c})
		switch lab.follow {
		case "nothing":
		case "space":
			segs = append(segs, seg{text: " ", raw: true, cp: c})
		default:
			if lab.tab > 0 {
				p.tabs = append(p.tabs, tab{pos: lab.tab, kind: "left", leader: "none"})
			}
			segs = append(segs, seg{kind: segTab, cp: c})
		}
	}
	if err := d.inline(n, base, &segs, 0); err != nil {
		return err
	}
	d.brk = p.brkNext && d.w == nil
	runs := d.runs(segs)
	if base.hidden && runs == "" {
		return nil
	}
	d.write("<w:p>" + p.xml(base) + runs + "</w:p>")
	return nil
}

// inline collects the runs of an element, in order with its children.
func (d *doc) inline(n *node, cp *chp, segs *[]seg, depth int) error {
	if depth > 40 {
		return nil
	}
	for _, k := range n.kids {
		if err := d.tick(); err != nil {
			return err
		}
		switch k.name {
		case "#text":
			*segs = append(*segs, seg{text: k.text, cp: cp})
		case "s":
			cnt := min(max(num(k.a("text:c"), 1), 1), 500)
			*segs = append(*segs, seg{text: strings.Repeat(" ", cnt), raw: true, cp: cp})
		case "tab":
			*segs = append(*segs, seg{kind: segTab, cp: cp})
		case "line-break":
			*segs = append(*segs, seg{kind: segBreak, cp: cp})
		case "span", "a", "meta", "ruby", "ruby-base":
			name := k.a("text:style-name")
			if k.name == "a" && name == "" {
				name = "Internet_20_link"
			}
			if err := d.inline(k, d.runProps(cp, name), segs, depth+1); err != nil {
				return err
			}
		case "note":
			if err := d.note(k, cp, segs); err != nil {
				return err
			}
		case "frame", "custom-shape", "rect", "ellipse", "circle", "line", "polyline", "polygon",
			"path", "connector", "g", "caption", "measure", "control":
			xml, err := d.frame(k, k)
			if err != nil {
				return err
			}
			if xml != "" {
				*segs = append(*segs, seg{kind: segXML, text: xml, cp: cp})
			}
		case "fieldmark":
			// A form field: only its box shows on paper.
			if strings.Contains(k.a("field:type"), "FORMCHECKBOX") {
				*segs = append(*segs, seg{text: "\u2610", cp: cp})
			}
		case "tracked-changes", "change", "change-start", "change-end", "deletion", "insertion",
			"bookmark", "bookmark-start", "bookmark-end", "reference-mark", "reference-mark-start",
			"reference-mark-end", "annotation", "annotation-end", "soft-page-break", "ruby-text",
			"hidden-text", "script", "title-template":
			// Marks of the file that print nothing.
		case "page-number":
			*segs = append(*segs, seg{kind: segField, text: " PAGE ", cp: cp})
		case "page-count":
			*segs = append(*segs, seg{kind: segField, text: " NUMPAGES ", cp: cp})
		default:
			if k.a("text:display") == "none" || strings.HasSuffix(k.name, "-mark") && k.name != "bibliography-mark" {
				continue
			}
			// A field shows the text it had when the file was saved.
			if err := d.inline(k, cp, segs, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// note writes the body of a footnote or an endnote and marks the place.
func (d *doc) note(k *node, cp *chp, segs *[]seg) error {
	body := k.kid("note-body")
	if body == nil || d.notes >= 20_000 {
		return nil
	}
	d.notes++
	xml, err := d.apart(body, d.page.textW)
	if err != nil {
		return err
	}
	super := cp.clone()
	super.vert = "superscript"
	kind, out := "footnote", &d.out.Footnotes
	if k.a("text:note-class") == "endnote" {
		kind, out = "endnote", &d.out.Endnotes
	}
	fmt.Fprintf(out, `<w:%s w:id="%d">`, kind, d.notes)
	out.Write(withMark(xml, `<w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:`+kind+`Ref/></w:r>`))
	fmt.Fprintf(out, `</w:%s>`, kind)
	*segs = append(*segs, seg{kind: segXML, text: fmt.Sprintf(`<w:r>%s<w:%sReference w:id="%d"/></w:r>`, super.rpr(), kind, d.notes)})
	return nil
}

// withMark puts the mark of a note in front of its first paragraph.
func withMark(note []byte, mark string) []byte {
	const end = "</w:pPr>"
	i := bytes.Index(note, []byte(end))
	if i < 0 || !bytes.HasPrefix(note, []byte("<w:p><w:pPr>")) {
		return slices.Concat([]byte("<w:p><w:pPr></w:pPr>"+mark+"</w:p>"), note)
	}
	gap := `<w:r><w:t xml:space="preserve"> </w:t></w:r>`
	if bytes.Contains(note[:i], []byte("w:hanging")) {
		gap = "<w:r><w:tab/></w:r>"
	}
	return slices.Insert(note, i+len(end), []byte(mark+gap)...)
}

// runs writes the runs of a paragraph, joining text of the same look and
// collapsing white space the way ODF asks.
func (d *doc) runs(segs []seg) string {
	w := &runWriter{}
	// White space folds only within a text; what stands between two texts ends it.
	mark := func(s seg) {
		w.set(s.cp)
		w.flush()
		w.seen, w.space = true, false
	}
	for _, s := range segs {
		if s.cp != nil && s.cp.hidden {
			continue
		}
		switch s.kind {
		case segText:
			w.set(s.cp)
			w.addText(s.text, s.raw)
		case segTab:
			mark(s)
			w.b.WriteString("<w:r>" + s.cp.rpr() + "<w:tab/></w:r>")
		case segBreak:
			mark(s)
			w.b.WriteString("<w:r>" + s.cp.rpr() + "<w:br/></w:r>")
		case segField:
			mark(s)
			rp := s.cp.rpr()
			w.b.WriteString("<w:r>" + rp + `<w:fldChar w:fldCharType="begin"/></w:r>`)
			w.b.WriteString("<w:r>" + rp + `<w:instrText xml:space="preserve">` + s.text + `</w:instrText></w:r>`)
			w.b.WriteString("<w:r>" + rp + `<w:fldChar w:fldCharType="separate"/></w:r>`)
			w.b.WriteString("<w:r>" + rp + "<w:t>1</w:t></w:r>")
			w.b.WriteString("<w:r>" + rp + `<w:fldChar w:fldCharType="end"/></w:r>`)
		case segXML:
			w.flush()
			w.b.WriteString(s.text)
			w.seen, w.space = true, false
		}
	}
	w.trim()
	return w.b.String()
}

// runWriter builds the runs of one paragraph.
type runWriter struct {
	b     strings.Builder
	cur   strings.Builder
	cp    *chp
	seen  bool // the paragraph already holds something
	space bool // the last character is a space
}

func (w *runWriter) set(cp *chp) {
	if w.cp == cp || (w.cp != nil && cp != nil && w.cp.eq(cp)) {
		if cp != nil {
			w.cp = cp
		}
		return
	}
	w.flush()
	w.cp = cp
}

func (w *runWriter) flush() {
	if w.cur.Len() == 0 {
		return
	}
	cp := w.cp
	s := w.cur.String()
	w.cur.Reset()
	if cp.asSize > 0 && cp.asSize != cp.size && strings.ContainsFunc(s, wide) {
		// Word has one size for all letters, so those of East Asia go apart.
		c := cp.clone()
		c.size, c.asSize = cp.asSize, 0
		plain := cp.clone()
		plain.asSize = 0
		for s != "" {
			w.cp = plain
			i := strings.IndexFunc(s, wide)
			if i == 0 {
				w.cp = c
				i = strings.IndexFunc(s, func(r rune) bool { return !wide(r) })
			}
			if i < 0 {
				i = len(s)
			}
			w.cur.WriteString(s[:i])
			w.flush()
			s = s[i:]
		}
		w.cp = cp
		return
	}
	if !cp.rtl && isRTL(s) {
		// A run of right-to-left letters makes the whole line go that way.
		c := cp.clone()
		c.rtl = true
		cp = c
	}
	w.b.WriteString("<w:r>" + cp.rpr() + `<w:t xml:space="preserve">` + ooxml.Escape(s) + "</w:t></w:r>")
}

// wide tells the letters of Chinese, Japanese and Korean.
func wide(r rune) bool {
	return r >= 0x2E80 && r <= 0xD7FF || r >= 0xF900 && r <= 0xFAFF || r >= 0xFF00 && r <= 0xFFEF || r >= 0x20000
}

// isRTL reports whether a text is mostly of the scripts that read from the
// right, so its run must be marked that way.
func isRTL(s string) bool {
	rtl, all := 0, 0
	for _, r := range s {
		switch {
		case r >= 0x0590 && r <= 0x08FF, r >= 0xFB1D && r <= 0xFDFF, r >= 0xFE70 && r <= 0xFEFF:
			rtl++
			all++
		case r >= '0' && r <= '9', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
			all++
		}
	}
	return rtl > 0 && rtl*2 >= all
}

// trim drops the space at the end of a paragraph.
func (w *runWriter) trim() {
	if w.cur.Len() == 0 {
		return
	}
	s := strings.TrimRight(w.cur.String(), " ")
	w.cur.Reset()
	w.cur.WriteString(s)
	w.flush()
}

// addText folds white space into single spaces, as ODF asks.
func (w *runWriter) addText(s string, raw bool) {
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			if raw {
				continue
			}
			r = ' '
		}
		if r == ' ' && !raw {
			if w.space || !w.seen {
				w.space = true
				continue
			}
			w.cur.WriteByte(' ')
			w.space = true
			w.seen = true
			continue
		}
		w.cur.WriteRune(r)
		w.space = r == ' '
		w.seen = true
	}
}
