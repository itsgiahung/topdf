package msppt

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// readFonts reads the names of the fonts a file uses, by the number its records
// give them.
func (p *ppt) readFonts(document record) {
	p.walk(document.body, 0, func(r record) {
		if r.typ != rtFontName || len(r.body) < 2 {
			return
		}
		name, _, _ := strings.Cut(cfb.UTF16(cfb.Cut(r.body, 0, 64)), "\x00")
		if name == "" {
			name = "Arial"
		}
		p.fonts = append(p.fonts, name)
	})
}

var defaultScheme = []string{"FFFFFF", "000000", "808080", "000000", "FFFFFF", "0000FF", "FF0000", "FFFF00"}

// readScheme reads the colours a file paints with, by the index its records give
// them.
func (p *ppt) readScheme(document record, masters []record) {
	var found record
	ok := false
	keep := func(r record) {
		if !ok && r.typ == rtColorScheme && r.inst == 1 {
			found, ok = r, true
		}
	}
	for _, master := range masters {
		p.walk(master.body, 0, keep)
	}
	p.walk(document.body, 0, keep)
	if !ok {
		p.scheme = defaultScheme
		return
	}
	if len(found.body) < 32 {
		return
	}
	for at := 0; at < 32; at += 4 {
		p.scheme = append(p.scheme, hex(cfb.U8(found.body, at), cfb.U8(found.body, at+1), cfb.U8(found.body, at+2)))
	}
}

// readMasterStyles reads the five levels of text style of every kind of text a
// master describes.
func (p *ppt) readMasterStyles(document record) {
	var atoms []record
	p.walk(document.body, 0, func(r record) { atoms = append(atoms, r) })
	for _, root := range split(p.stream) {
		if root.typ == rtMainMaster {
			p.walk(root.body, 0, func(r record) { atoms = append(atoms, r) })
		}
	}
	for _, atom := range atoms {
		if atom.typ != rtMasterStyle || len(atom.body) < 2 {
			continue
		}
		if _, seen := p.masters[atom.inst]; seen {
			continue
		}
		levels, at := cfb.U16(atom.body, 0), 2
		var styles []masterStyle
		for range min(levels, 5) {
			if atom.inst >= 5 {
				at += 2
			}
			if at > len(atom.body)-4 {
				break
			}
			next, look := p.paraProps(atom.body, at+4, cfb.U32(atom.body, at))
			at = next
			if at > len(atom.body)-4 {
				break
			}
			next, text := p.charStyle(atom.body, at+4, cfb.U32(atom.body, at))
			at = next
			styles = append(styles, masterStyle{run: text, para: look})
		}
		if len(styles) > 0 {
			p.masters[atom.inst] = styles
		}
	}
	for _, pair := range [][2]int{{5, 1}, {6, 0}, {7, 1}, {8, 1}} {
		child, parent := p.masters[pair[0]], p.masters[pair[1]]
		if len(child) == 0 || len(parent) == 0 {
			continue
		}
		merged := make([]masterStyle, len(child))
		for i, own := range child {
			merged[i] = own.over(parent[min(i, len(parent)-1)])
		}
		p.masters[pair[0]] = merged
	}
}

// textContents reads the text of a shape: the runs of each paragraph with the
// looks the slide gives them.
func (p *ppt) textContents(list []record, textType int) []textContent {
	var out []textContent
	total := 0
	for i, r := range list {
		if r.typ == rtTextHeader && len(r.body) >= 4 {
			textType = cfb.U32(r.body, 0)
			continue
		}
		value, ok := p.text(r)
		if !ok {
			continue
		}
		total += len(value)
		if total > maxText {
			panic("too much text")
		}
		tail := list[i+1:]
		end := len(tail)
		for j, c := range tail {
			if c.typ == rtTextChars || c.typ == rtTextBytes || c.typ == rtSlidePersist {
				end = j
				break
			}
		}
		related := tail[:end]
		var style, rulerAtom record
		haveStyle, haveRuler := false, false
		for _, c := range related {
			if c.typ == rtStyleTextProp && !haveStyle {
				style, haveStyle = c, true
			}
			if c.typ == rtTextRuler && !haveRuler {
				rulerAtom, haveRuler = c, true
			}
		}
		var ruler [5]rule
		var tabSize num
		var tabs []tab
		if haveRuler {
			ruler, tabSize, tabs = parseRuler(rulerAtom.body)
		}
		master := p.masters[textType]
		var base *masterStyle
		if len(master) > 0 {
			base = &master[0]
		}
		if haveStyle {
			out = append(out, p.styleText(value, style.body, master, textType, ruler, tabSize, tabs))
			continue
		}
		out = append(out, p.plainText(value, base, textType, ruler, tabSize, tabs))
	}
	return out
}

// plainText is the text of a shape that says nothing about its looks.
func (p *ppt) plainText(text string, base *masterStyle, textType int, ruler [5]rule, tabSize num, tabs []tab) textContent {
	var masterPara para
	var masterRun *run
	if base != nil {
		masterPara, masterRun = base.para, &base.run
	}
	content := textContent{text: text, textType: textType, tabSize: tabSize, tabs: tabs,
		runs: []run{mergeStyle(text, run{}, masterRun)}}
	for range strings.Split(text, "\r") {
		content.aligns = append(content.aligns, masterPara.align)
		content.bullets = append(content.bullets, masterPara.bullet == on)
		content.levels = append(content.levels, 0)
		content.chars = append(content.chars, masterPara.char)
		content.faces = append(content.faces, masterPara.face)
		content.colors = append(content.colors, masterPara.color)
		content.sizes = append(content.sizes, masterPara.size)
		content.colorsOwn = append(content.colorsOwn, false)
		content.sizesOwn = append(content.sizesOwn, false)
		left, indent := ruler[0].left, ruler[0].indent
		if !left.ok {
			left = masterPara.left
		}
		if !indent.ok {
			indent = masterPara.indent
		}
		content.lefts = append(content.lefts, left)
		content.indents = append(content.indents, indent)
		content.lines = append(content.lines, masterPara.line)
		content.befores = append(content.befores, masterPara.before)
		content.afters = append(content.afters, masterPara.after)
	}
	return content
}

// externalText maps a slide to the text the document keeps for it, which older
// files hold there instead of in the shapes.
func (p *ppt) externalText() map[int][]textContent {
	grouped := map[int][]record{}
	var order []int
	p.walk(p.document.body, 0, func(r record) {
		if r.typ != rtSlideListText || r.inst != 0 {
			return
		}
		current, have := 0, false
		for _, child := range split(r.body) {
			if child.typ == rtSlidePersist && len(child.body) >= 4 {
				current, have = cfb.U32(child.body, 0), true
				if _, seen := grouped[current]; !seen {
					order = append(order, current)
				}
				grouped[current] = grouped[current]
				continue
			}
			if have {
				grouped[current] = append(grouped[current], child)
			}
		}
	})
	out := map[int][]textContent{}
	for _, ref := range order {
		out[ref] = p.textContents(grouped[ref], 4)
	}
	return out
}
