package rtfdocx

import (
	"fmt"
	"strconv"
	"strings"
)

// runRange reads part of the file now, with the state it has.
func (c *conv) runRange(lo, hi int) error {
	saveLo, saveHi := c.lo, c.hi
	c.lo, c.hi = lo, hi
	st, stack := c.st, c.stack
	c.stack = nil
	err := c.run()
	c.flushRaw()
	c.lo, c.hi, c.st, c.stack = saveLo, saveHi, st, stack
	return err
}

// edge reads a header or a footer and puts it on the page being read.
func (c *conv) edge(name string, i int) error {
	kind := "default"
	switch name {
	case "headerf", "footerf":
		kind = "first"
	case "headerl", "footerl": // of left pages, when the two sides differ
		kind = "even"
		c.doc.EvenOdd = true
	}
	if *c.edges++; *c.edges > 2000 {
		return nil
	}
	end := c.d.match[i]
	sub := c.child(i+1, end)
	if err := sub.run(); err != nil {
		return err
	}
	sub.flushPara()
	sub.settle(0)
	if len(sub.blocks) == 0 {
		return nil
	}
	var b strings.Builder
	sub.writeBlocks(&b, sub.blocks)
	*c.wrote += b.Len()
	footer := strings.HasPrefix(name, "footer")
	var id string
	if footer {
		id = c.doc.Footer([]byte(b.String()))
	} else {
		id = c.doc.Header([]byte(b.String()))
	}
	if id == "" {
		return nil
	}
	entry := id + ":" + kind
	if footer {
		c.ftrs = append(c.ftrs, entry)
	} else {
		c.hdrs = append(c.hdrs, entry)
	}
	// \header is for every page; Word wants it named again for the left ones.
	if c.doc.EvenOdd && (name == "header" || name == "footer") {
		if footer {
			c.ftrs = append(c.ftrs, id+":even")
		} else {
			c.hdrs = append(c.hdrs, id+":even")
		}
	}
	return nil
}

// field turns PAGE and NUMPAGES into a field the reader fills in, and any other
// field into the result it was given.
func (c *conv) field(i int) error {
	end := c.d.match[i]
	inst := ""
	resLo, resHi := -1, -1
	for j := i + 1; j < end; j++ {
		if c.d.tk[j].kind != tGroupOpen {
			continue
		}
		sub := c.d.match[j]
		k := j + 1
		if k < sub && c.d.tk[k].kind == tSymbol && c.d.tk[k].name == "*" {
			k++
		}
		if k < sub && c.d.tk[k].kind == tWord {
			switch c.d.tk[k].name {
			case "fldinst":
				inst = c.plainText(k+1, sub)
			case "fldrslt":
				resLo, resHi = k+1, sub
			}
		}
		j = sub
	}
	switch firstWord(inst) {
	case "PAGE", "NUMPAGES", "SECTIONPAGES":
		return c.numberField(inst, resLo, resHi)
	case "FORMCHECKBOX":
		c.checkBox(i, end)
		return nil
	}
	if resLo < 0 {
		return nil
	}
	return c.runRange(resLo, resHi)
}

// checkBox writes a check box of a form, in the state its \formfield gives.
func (c *conv) checkBox(from, to int) {
	res, def, hps, exact := 25, 0, 0, false
	for _, t := range c.d.tk[from:to] {
		if t.kind != tWord {
			continue
		}
		switch t.name {
		case "ffres":
			res = t.n
		case "ffdefres":
			def = t.n
		case "ffhps":
			hps = max(2, min(1584, t.n))
		case "ffsize":
			exact = t.n == 1
		}
	}
	if res == 25 { // never ticked or cleared: as it starts
		res = def
	}
	size := "<w:sizeAuto/>"
	if exact && hps > 0 {
		size = `<w:size w:val="` + strconv.Itoa(hps) + `"/>`
	}
	c.closeRun()
	p := c.paraNow()
	run := "<w:r>" + c.rPr(c.st.chp)
	p.parts = append(p.parts, run+`<w:fldChar w:fldCharType="begin"><w:ffData><w:checkBox>`+size+`<w:checked w:val="`+strconv.Itoa(res&1)+
		`"/></w:checkBox></w:ffData></w:fldChar></w:r>`+run+`<w:instrText xml:space="preserve"> FORMCHECKBOX </w:instrText></w:r>`+
		run+`<w:fldChar w:fldCharType="separate"/></w:r>`+run+`<w:fldChar w:fldCharType="end"/></w:r>`)
}

// numberField writes a field whose value the reader works out.
func (c *conv) numberField(inst string, lo, hi int) error {
	c.closeRun()
	p := c.paraNow()
	mark := len(p.parts)
	if lo >= 0 {
		if err := c.runRange(lo, hi); err != nil {
			return err
		}
		if c.para != p {
			return nil // a paragraph break inside the result
		}
		c.closeRun()
	}
	inner := p.parts[mark:]
	if len(inner) == 0 {
		inner = []string{"<w:r>" + c.rPr(c.st.chp) + `<w:t>1</w:t></w:r>`}
	}
	one := `<w:fldSimple w:instr=" ` + escape(inst) + ` ">` + strings.Join(inner, "") + `</w:fldSimple>`
	p.parts = append(p.parts[:mark:mark], one)
	return nil
}

// pageNumber writes \chpgn, the number the page carries.
func (c *conv) pageNumber() {
	c.closeRun()
	p := c.paraNow()
	p.parts = append(p.parts, `<w:fldSimple w:instr=" PAGE "><w:r>`+c.rPr(c.st.chp)+`<w:t>1</w:t></w:r></w:fldSimple>`)
}

// footnote puts a note at the foot of the page, or at the end of the text, and a mark where it was called.
func (c *conv) footnote(i int) error {
	if c.notes >= 2000 {
		return nil
	}
	c.notes++
	id := c.notes
	end := c.d.match[i]
	sub := c.child(i+1, end)
	if err := sub.run(); err != nil {
		return err
	}
	sub.flushPara()
	sub.settle(0)
	c.notes = sub.notes // a note may hold notes
	kind, out := "footnote", &c.doc.Footnotes
	for _, t := range c.d.tk[i:min(i+8, end)] {
		if t.kind == tWord && t.name == "ftnalt" {
			kind, out = "endnote", &c.doc.Endnotes
		}
	}
	mark := `<w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:` + kind + `Ref/></w:r>`
	if len(sub.blocks) > 0 {
		if p, ok := sub.blocks[0].(*paraBlock); ok {
			p.parts = append([]string{mark}, p.parts...)
		} else {
			sub.blocks = append([]any{&paraBlock{parts: []string{mark}}}, sub.blocks...)
		}
	} else {
		sub.blocks = []any{&paraBlock{parts: []string{mark}}}
	}
	var b strings.Builder
	sub.writeBlocks(&b, sub.blocks)
	*c.wrote += b.Len()
	fmt.Fprintf(out, `<w:%s w:id="%d">%s</w:%s>`, kind, id, b.String(), kind)
	c.closeRun()
	p := c.paraNow()
	p.parts = append(p.parts, fmt.Sprintf(`<w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:%sReference w:id="%d"/></w:r>`, kind, id))
	return nil
}

// listPrefix reads the bullet or the number of a list item and puts it in front
// of the paragraph that follows.
func (c *conv) listPrefix(i int) error {
	end := c.d.match[i]
	sub := c.child(i+1, end)
	if err := sub.run(); err != nil {
		return err
	}
	sub.flushPara()
	var parts []string
	for _, bl := range sub.blocks {
		if p, ok := bl.(*paraBlock); ok {
			parts = append(parts, p.parts...)
		}
	}
	c.prefix = parts
	return nil
}

func firstWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return strings.ToUpper(f[0])
}
