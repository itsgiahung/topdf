package msppt

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/odraw"
)

// drawn is a shape a slide paints.
type drawn struct {
	preset string
	box
	fill, line, dash, pattern string
	back, paint               string
	rotation                  int
	flipH, flipV              bool
	path                      *odraw.Path
	lineWidth                 num
	head, tail                *[3]string
	adjust                    []int
	fromMaster                bool
}

// slide is a slide ready to be written.
type slide struct {
	boxes    []textBox
	pictures []picture
	shapes   []drawn
	back     background
	footer   *headerFooter
	hidden   bool
}

// headerFooter is the date, header, footer and slide number of a slide.
type headerFooter struct {
	date, header, footer                string
	dateAuto, showNumber                bool
	datePlace, footerPlace, numberPlace *textBox
}

// read reads the whole presentation.
func (p *ppt) read() error {
	switch {
	case len(p.user) >= 16 && string(p.user[12:16]) == "\xdf\xc4\xd1\xf3":
		return ErrPassword
	case len(p.user) < 8 || cfb.U16(p.user, 2) != 0x0FF6:
		return cfb.ErrBroken // PowerPoint 95 and older
	}
	p.props = p.persist()
	document, ok := p.findDocument()
	if !ok {
		return cfb.ErrBroken
	}
	p.document = document
	p.readFonts(document)
	var roots []record
	for _, r := range split(p.stream) {
		if r.typ == rtMainMaster {
			roots = append(roots, r)
		}
	}
	p.readScheme(document, roots)
	p.readMasterStyles(document)
	p.readPictures()
	p.footer = p.headerFooterOf(document, nil, 3)
	p.width, p.height = p.size(document)
	external := p.externalText()
	omitTitle := p.omitTitlePlace(document)

	// Masters, by the id their slides give them, and the one to fall back on.
	masters := map[int]record{}
	var order []int
	for _, e := range p.entries(document, 1) {
		off, ok := p.props[e[0]]
		if !ok {
			continue
		}
		r, ok := p.at(off)
		if !ok || r.typ != rtMainMaster && r.typ != rtSlide {
			continue
		}
		if _, seen := masters[e[1]]; !seen {
			order = append(order, e[1])
		}
		masters[e[1]] = r
	}
	var fallback *record
	if len(order) > 0 {
		first := masters[order[0]]
		fallback = &first
	}
	masterOf := func(s record) *record {
		if id := p.masterID(s); id != 0 {
			if m, ok := masters[id]; ok {
				return &m
			}
		}
		return fallback
	}

	seen := map[int]bool{}
	for _, e := range p.entries(document, 0) {
		off, ok := p.props[e[0]]
		if !ok || off >= len(p.stream) || seen[off] {
			continue
		}
		s, ok := p.at(off)
		if !ok || s.typ != rtSlide {
			continue
		}
		seen[off] = true
		p.pages = append(p.pages, p.parseSlide(s, external[e[0]], masterOf(s), omitTitle))
	}
	if len(p.pages) == 0 {
		// A file whose lists were lost still has its slides in the document.
		p.walk(document.body, 0, func(s record) {
			if s.typ == rtSlide {
				p.pages = append(p.pages, p.parseSlide(s, nil, masterOf(s), omitTitle))
			}
		})
	}
	return nil
}

// findDocument reads the record the whole presentation hangs from.
func (p *ppt) findDocument() (record, bool) {
	if off, ok := p.props[1]; ok {
		if r, ok := p.at(off); ok && r.typ == rtDocument && r.ver == containerVersion {
			return r, true
		}
	}
	roots := split(p.stream)
	for i := len(roots) - 1; i >= 0; i-- {
		if roots[i].typ == rtDocument && roots[i].ver == containerVersion {
			return roots[i], true
		}
	}
	return record{}, false
}

// headerFooterOf reads the date, header, footer and slide number of a record,
// over those of what it follows.
func (p *ppt) headerFooterOf(r record, base *headerFooter, instance int) *headerFooter {
	var container record
	ok := false
	p.walk(r.body, 0, func(c record) {
		if !ok && c.typ == 4057 && c.ver == containerVersion && c.inst == instance {
			container, ok = c, true
		}
	})
	if !ok {
		return base
	}
	children := split(container.body)
	atom, ok := child(children, 4058)
	if !ok || len(atom.body) < 4 {
		return base
	}
	mask := cfb.U16(atom.body, 2)
	words := map[int]string{}
	for _, c := range children {
		if c.typ == 4026 {
			words[c.inst], _, _ = strings.Cut(cfb.UTF16(c.body), "\x00")
		}
	}
	out := headerFooter{}
	if base != nil {
		out = *base
	}
	if mask&0x04 != 0 {
		out.date = words[0]
	}
	if mask&0x10 != 0 {
		out.header = words[1]
	}
	if mask&0x20 != 0 {
		out.footer = words[2]
	}
	out.dateAuto = mask&1 != 0 && mask&2 != 0
	out.showNumber = mask&0x08 != 0
	return &out
}

// footerTemplates reads the places a master keeps for the date, the slide number
// and the footer.
func (p *ppt) footerTemplates(master *record) map[int]textBox {
	out := map[int]textBox{}
	if master == nil {
		return out
	}
	boxes := p.shapeTexts(*master, nil, false, nil)
	p.shapes(*master, nil, func(shape record, space *groupSpace) {
		placement := p.placementID(shape)
		if placement != 7 && placement != 8 && placement != 9 {
			return
		}
		place := p.anchor(split(shape.body), 0, space, 1)
		for _, b := range boxes {
			if b.placeholder && b.box == place {
				out[placement] = b
				return
			}
		}
	})
	return out
}

// withFooterTemplates puts the places of a master into a slide's header and
// footer.
func (p *ppt) withFooterTemplates(value *headerFooter, master *record) *headerFooter {
	if value == nil {
		return nil
	}
	templates := p.footerTemplates(master)
	out := *value
	if t, ok := templates[7]; ok {
		out.datePlace = &t
	}
	if t, ok := templates[8]; ok {
		out.numberPlace = &t
	}
	if t, ok := templates[9]; ok {
		out.footerPlace = &t
	}
	return &out
}

// clip keeps the part of a shape that shows on the slide.
func clip(b box, preset string, width, height int) (box, bool) {
	left, top := max(0, b.left), max(0, b.top)
	right, bottom := min(width, b.left+b.width), min(height, b.top+b.height)
	if right > left && bottom > top {
		return box{left, top, right - left, bottom - top}, true
	}
	if preset == "line" && right >= left && bottom >= top && (right > left || bottom > top) {
		return box{left, top, right - left, bottom - top}, true
	}
	return box{}, false
}

// parseSlide reads one slide, with what its master gives it.
func (p *ppt) parseSlide(r record, external []textContent, master *record, omitTitle bool) slide {
	var out slide
	boxes := p.shapeTexts(r, external, false, p.masterAnchors(master))
	if len(boxes) == 0 {
		// Nothing could be read as a shape: keep the text that is left.
		index := 0
		p.walk(r.body, 0, func(c record) {
			if words, ok := p.text(c); ok && words != "" {
				boxes = append(boxes, plainBox(words, index))
				index++
			}
		})
	}
	out.back = p.backgroundOf(r)
	if master != nil {
		under := p.backgroundOf(*master)
		// A master's gradient shows through a slide that only has a flat fill.
		if out.back.image == nil && under.end != "" && out.back.end == "" {
			out.back = under
		} else if out.back.image == nil && out.back.color == "" {
			out.back = under
		}
	}
	inherits := p.inheritsMasterObjects(r)
	var masterBoxes []textBox
	if master != nil && inherits {
		for _, b := range p.shapeTexts(*master, nil, true, nil) {
			if strings.TrimSpace(b.content.text) == "" || strings.TrimSpace(b.content.text) == "*" && b.field == "" {
				continue
			}
			masterBoxes = append(masterBoxes, b)
		}
		for _, one := range p.shapePictures(*master) {
			out.pictures = append(out.pictures, one)
		}
		for _, shape := range p.drawnShapes(*master) {
			if clipped, ok := clip(shape.box, shape.preset, p.width, p.height); ok {
				shape.box, shape.fromMaster = clipped, true
				out.shapes = append(out.shapes, shape)
			}
		}
	}
	for _, shape := range p.drawnShapes(r) {
		if clipped, ok := clip(shape.box, shape.preset, p.width, p.height); ok {
			shape.box = clipped
			out.shapes = append(out.shapes, shape)
		}
	}
	out.boxes = append(masterBoxes, boxes...)
	out.pictures = append(out.pictures, p.shapePictures(r)...)
	if atom, ok := p.first(r.body, rtShowSlideInfo); ok && len(atom.body) >= 12 {
		out.hidden = cfb.U16(atom.body, 10)&4 != 0
	}
	if inherits && !(omitTitle && master != nil && master.typ == rtSlide) {
		out.footer = p.withFooterTemplates(p.headerFooterOf(r, p.footer, 0), master)
	}
	return out
}

// plainBox puts text that no shape gave a place for.
func plainBox(words string, index int) textBox {
	return textBox{
		content: textContent{text: words, runs: []run{{text: words}}},
		box:     box{288, 288 + index*576, 5184, 432},
	}
}

// drawnShapes reads the shapes of a slide or master that paint something.
func (p *ppt) drawnShapes(r record) []drawn {
	var out []drawn
	p.shapes(r, nil, func(shape record, space *groupSpace) {
		children := split(shape.body)
		if p.backgroundShape(children) || p.isPlaceholder(shape) {
			return
		}
		// A shape with text is written with its text, and paints itself there.
		if textbox, ok := child(children, rtClientText); ok && p.hasText(textbox) {
			return
		}
		sp, ok := child(children, rtSpShape)
		if !ok || len(sp.body) < 8 {
			return
		}
		_, hasClient := child(children, rtClientAnch)
		_, hasChild := child(children, rtChildAnch)
		if !hasClient && !hasChild {
			return
		}
		if cfb.U32(sp.body, 4)&1 != 0 { // the shape that stands for a group
			return
		}
		fopt, ok := child(children, rtFopt)
		if !ok {
			return
		}
		properties, complex := foptProperties(fopt), odraw.Complex(odraw.Record{Kind: fopt.typ, Instance: fopt.inst, Body: fopt.body})
		if _, taken := p.images[properties[260]]; taken {
			return
		}
		fill, line, dash, pattern, back, paint := p.shapeStyle(properties, complex)
		if fill == "" && !hasKey(properties, 385) && hasFill(properties) {
			// A shape of a known kind comes with a white fill; text does not.
			fill = "FFFFFF"
		}
		if isWordArt(sp.inst) && complex[192] != nil {
			return
		}
		var path *odraw.Path
		if odraw.HasPath(sp.inst, complex) {
			path = odraw.Freeform(properties, complex)
		}
		preset := odraw.Presets[sp.inst]
		switch {
		case sp.inst == 0:
			if path == nil {
				return
			}
			preset = "custom"
		case path != nil:
			preset = "custom"
		case preset == "":
			return
		}
		if fill == "" && line == "" && path == nil {
			return
		}
		minimum := 1
		if sp.inst == 20 { // a line has no thickness of its own
			minimum = 0
		}
		rotation, flipH, flipV := p.transform(children, properties)
		rotation, flipH, flipV = connectorTransform(sp.inst, rotation, flipH, flipV)
		rotation, flipH, flipV = drawingmlTransform(sp.inst, rotation, flipH, flipV)
		rotation, flipH, flipV = combineTransform(rotation, flipH, flipV, space)
		out = append(out, drawn{
			preset: preset, box: p.anchor(children, len(out), space, minimum),
			fill: fill, line: line, dash: dash, pattern: pattern, back: back, paint: paint,
			rotation: rotation, flipH: flipH, flipV: flipV, path: path,
			lineWidth: p.lineWidth(properties, space),
			head:      lineEnd(properties, 464, 466, 467), tail: lineEnd(properties, 465, 468, 469),
			adjust: adjustments(sp.inst, properties),
		})
	})
	return out
}

// masterLevel is the look a master gives to the first level of text.
const masterLevel = `<a:lvl1pPr marL="0" algn="l" defTabSz="914400" rtl="0" eaLnBrk="1" latinLnBrk="0" hangingPunct="1">` +
	`<a:defRPr sz="1800" kern="1200"><a:solidFill><a:schemeClr val="tx1"/></a:solidFill>` +
	`<a:latin typeface="+mn-lt"/><a:ea typeface="+mn-ea"/><a:cs typeface="+mn-cs"/></a:defRPr></a:lvl1pPr>`

// theme gives the presentation the colours and fonts of Office.
const theme = header + `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="msppt">` +
	`<a:themeElements><a:clrScheme name="Office">` +
	`<a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1>` +
	`<a:lt1><a:sysClr val="window" lastClr="FFFFFF"/></a:lt1>` +
	`<a:dk2><a:srgbClr val="1F497D"/></a:dk2><a:lt2><a:srgbClr val="EEECE1"/></a:lt2>` +
	`<a:accent1><a:srgbClr val="4F81BD"/></a:accent1><a:accent2><a:srgbClr val="C0504D"/></a:accent2>` +
	`<a:accent3><a:srgbClr val="9BBB59"/></a:accent3><a:accent4><a:srgbClr val="8064A2"/></a:accent4>` +
	`<a:accent5><a:srgbClr val="4BACC6"/></a:accent5><a:accent6><a:srgbClr val="F79646"/></a:accent6>` +
	`<a:hlink><a:srgbClr val="0000FF"/></a:hlink><a:folHlink><a:srgbClr val="800080"/></a:folHlink>` +
	`</a:clrScheme><a:fontScheme name="Office">` +
	`<a:majorFont><a:latin typeface="Arial"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont>` +
	`<a:minorFont><a:latin typeface="Arial"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont>` +
	`</a:fontScheme><a:fmtScheme name="Office">` +
	`<a:fillStyleLst>` + themeFill + themeFill + themeFill + `</a:fillStyleLst>` +
	`<a:lnStyleLst>` + themeLine + themeLine + themeLine + `</a:lnStyleLst>` +
	`<a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>` +
	`<a:bgFillStyleLst>` + themeFill + themeFill + themeFill + `</a:bgFillStyleLst>` +
	`</a:fmtScheme></a:themeElements></a:theme>`

const (
	themeFill = `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	themeLine = `<a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:prstDash val="solid"/></a:ln>`
)

// hasText tells whether a shape of a slide carries text that prints.
func (p *ppt) hasText(textbox record) bool {
	found := false
	p.walk(textbox.body, 0, func(r record) {
		found = found || r.typ == rtTextChars || r.typ == rtTextBytes || r.typ == rtOutlineRef
	})
	return found
}

// backgroundShape tells whether a shape is there only to paint a background.
func (p *ppt) backgroundShape(children []record) bool {
	sp, ok := child(children, rtSpShape)
	return ok && len(sp.body) >= 8 && cfb.U32(sp.body, 4)&0x400 != 0
}
