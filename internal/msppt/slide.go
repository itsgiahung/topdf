package msppt

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/odraw"
)

// ppt is a presentation being read.
type ppt struct {
	stream, pictures, user []byte
	document               record
	props                  map[int]int // persist id to offset
	fonts                  []string
	scheme                 []string // the colours of the scheme, by index
	masters                map[int][]masterStyle
	images                 map[int]image
	pages                  []slide
	width, height          int
	footer                 *headerFooter
	work, depth            int
}

// image is a picture taken out of the store of pictures.
type image struct {
	data []byte
	kind string
}

// textBox is a shape that shows text.
type textBox struct {
	content                   textContent
	box                       box
	rotation                  int
	flipH, flipV              bool
	fill, line, dash, pattern string
	back                      string
	anchor, preset            string
	autoFit, fitShape, wrap   bool
	paint                     string
	insets                    [4]num // left, top, right, bottom
	lineWidth                 num
	tabSize                   num
	head, tail                *[3]string
	field                     string
	placeholder               bool
	path                      *odraw.Path
	adjust                    []int
}

// descendants lists the records inside a body, each before its own children.
func (p *ppt) descendants(body []byte) []record {
	var out []record
	p.walk(body, 0, func(r record) { out = append(out, r) })
	return out
}

// isPlaceholder tells whether a shape stands in for a place the master describes.
func (p *ppt) isPlaceholder(shape record) bool {
	for _, c := range split(shape.body) {
		if c.typ != rtClientData {
			continue
		}
		found := false
		p.walk(c.body, 0, func(r record) {
			found = found || r.typ == 3011
		})
		if found {
			return true
		}
	}
	return false
}

// The schemes of [MS-PPT] TextAutoNumberSchemeEnum, by their number.
var numberSchemes = []string{"alphaLcPeriod", "alphaUcPeriod", "arabicParenR", "arabicPeriod",
	"romanLcParenBoth", "romanLcParenR", "romanLcPeriod", "romanUcPeriod", "alphaLcParenBoth",
	"alphaLcParenR", "alphaUcParenBoth", "alphaUcParenR", "arabicParenBoth", "arabicPlain",
	"romanUcParenBoth", "romanUcParenR", "ea1ChsPlain", "ea1ChsPeriod", "circleNumDbPlain",
	"circleNumWdWhitePlain", "circleNumWdBlackPlain"}

// autoNumber reads how a shape numbers its paragraphs, from the StyleTextProp9
// records of its client data: one entry for each value of pp9rt in the looks of
// its runs, "" where a paragraph keeps its mark.
// shortcut: lists kept in the outline of the document are not read.
func (p *ppt) autoNumber(shape record) []string {
	var out []string
	for _, c := range split(shape.body) {
		if c.typ != rtClientData {
			continue
		}
		var read func(record)
		read = func(r record) {
			// The data of a tag (BinaryTagDataBlob) holds records of its own.
			if r.typ == 0x138B {
				p.walk(r.body, 0, read)
			}
			if r.typ == 0x0FAC && out == nil {
				out = numberingOf(r.body)
			}
		}
		p.walk(c.body, 0, read)
	}
	return out
}

// numberingOf reads the entries of a StyleTextProp9Atom.
func numberingOf(body []byte) []string {
	var out []string
	for at := 0; len(body)-at >= 4; {
		mask := cfb.U32(body, at)
		at += 4
		if mask&0x00800000 != 0 { // a picture as the mark
			at += 2
		}
		numbered, scheme, start := false, 3, 1
		if mask&0x02000000 != 0 {
			numbered = cfb.U16(body, at) != 0
			at += 2
		}
		if mask&0x01000000 != 0 {
			scheme, start = cfb.U16(body, at), cfb.U16(body, at+2)
			at += 4
		}
		entry := ""
		if numbered && scheme < len(numberSchemes) {
			entry = fmt.Sprintf(`type="%s" startAt="%d"`, numberSchemes[scheme], max(start, 1))
		}
		out = append(out, entry)
		// The character and the language looks that follow only move the place.
		if cfb.U32(body, at)&0x00100000 != 0 {
			at += 4
		}
		at += 4
		special := cfb.U32(body, at)
		at += 4
		for _, field := range [][2]int{{0x1, 2}, {0x2, 2}, {0x4, 2}, {0x40, 2}, {0x20, 4}} {
			if special&field[0] != 0 {
				at += field[1]
			}
		}
		if special&0x200 != 0 {
			at += 4 + 4*min(cfb.U32(body, at), len(body))
		}
	}
	return out
}

// placementID is which place of the master a shape stands in for, 0 for none.
func (p *ppt) placementID(shape record) int {
	for _, c := range split(shape.body) {
		if c.typ != rtClientData {
			continue
		}
		var found record
		ok := false
		p.walk(c.body, 0, func(r record) {
			if !ok && r.typ == 3011 && len(r.body) >= 5 {
				found, ok = r, true
			}
		})
		if ok {
			return cfb.U8(found.body, 4)
		}
	}
	return 0
}

// masterAnchors gives, by place, where a master puts the text of a place.
func (p *ppt) masterAnchors(master *record) map[int]int {
	anchors := map[int]int{}
	if master == nil {
		return anchors
	}
	p.shapes(*master, nil, func(shape record, space *groupSpace) {
		placement := p.placementID(shape)
		if placement == 0 {
			return
		}
		children := split(shape.body)
		properties := map[int]int{}
		if fopt, ok := child(children, rtFopt); ok {
			properties = foptProperties(fopt)
		}
		if anchor, ok := properties[135]; ok {
			anchors[placement] = anchor
		}
	})
	// Which place of a master stands in for which place of a slide.
	byPlace := map[int]int{13: 1, 14: 2, 15: 3, 16: 4, 17: 1, 18: 2}
	out := map[int]int{}
	for slide, master := range byPlace {
		if anchor, ok := anchors[master]; ok {
			out[slide] = anchor
		}
	}
	return out
}

// shapeTexts reads the shapes of a slide or master that show text.
func (p *ppt) shapeTexts(r record, external []textContent, skipPlaceholders bool, anchors map[int]int) []textBox {
	var out []textBox
	p.shapes(r, nil, func(shape record, space *groupSpace) {
		placeholder := p.isPlaceholder(shape)
		if skipPlaceholders && placeholder {
			return
		}
		children := split(shape.body)
		textbox, ok := child(children, rtClientText)
		if !ok {
			if art, ok := p.wordArt(shape, len(out), space); ok {
				out = append(out, art)
			}
			return
		}
		contents := p.textContents(p.descendants(textbox.body), 4)
		var content *textContent
		if len(contents) > 0 {
			content = &contents[0]
		}
		if content == nil {
			if reference, ok := p.first(textbox.body, rtOutlineRef); ok && len(reference.body) >= 4 {
				index := cfb.U32(reference.body, 0)
				tries := []int{index, index - 1}
				if index == 0 {
					tries = []int{0}
				}
				for _, candidate := range tries {
					if candidate >= 0 && candidate < len(external) {
						content = &external[candidate]
						break
					}
				}
			}
		}
		if content == nil {
			return
		}
		place := p.anchor(children, len(out), space, 1)
		properties := map[int]int{}
		var complex map[int][]byte
		if fopt, ok := child(children, rtFopt); ok {
			properties, complex = foptProperties(fopt), odraw.Complex(odraw.Record{Kind: fopt.typ, Instance: fopt.inst, Body: fopt.body})
		}
		fill, line, dash, pattern, back, paint := p.shapeStyle(properties, complex)
		turn, flipH, flipV := p.transform(children, properties)
		rotation, flipH, flipV := combineTransform(turn, flipH, flipV, space)
		preset := "rect"
		var path *odraw.Path
		var adjust []int
		if sp, ok := child(children, rtSpShape); ok {
			if name, ok := odraw.Presets[sp.inst]; ok {
				preset = name
			}
			// A kind without a preset is drawn by its own path.
			if odraw.HasPath(sp.inst, complex) {
				path = odraw.Freeform(properties, complex)
			}
			adjust = adjustments(sp.inst, properties)
		}
		textAnchor, hasAnchor := properties[135]
		if !hasAnchor && len(anchors) > 0 {
			textAnchor, hasAnchor = anchors[p.placementID(shape)]
		}
		anchor := ""
		switch {
		case hasAnchor && (textAnchor == 1 || textAnchor == 4):
			anchor = "ctr"
		case hasAnchor && (textAnchor == 2 || textAnchor == 5):
			anchor = "b"
		case !hasAnchor && placeholder && (content.textType == 0 || content.textType == 6):
			anchor = "ctr"
		}
		flags := properties[191]
		autoFit := placeholder && (content.textType == 1 || content.textType == 5 ||
			content.textType == 7 || content.textType == 8) || flags&0x40000 != 0 && flags&0x4 != 0
		fitShape := flags&0x20000 != 0 && flags&0x2 != 0
		wrap := properties[133] != 2
		if fitShape && !wrap && fill == "" && line == "" {
			if width := unwrappedWidth(content); width > place.width {
				growth := width - place.width
				if centred(content) {
					place.left -= mul(float64(growth) / 2)
				} else if rightAligned(content) {
					place.left -= growth
				}
				place.width = width
			}
		} else if fitShape && wrap {
			height := wrappedHeight(content, place.width, insetsOf(properties))
			if height > place.height {
				growth := height - place.height
				if anchor == "ctr" {
					place.top -= mul(float64(growth) / 2)
				} else if anchor == "b" {
					place.top -= growth
				}
				place.height = height
			}
		}
		if !placeholder {
			for i := range content.colors {
				if i < len(content.colorsOwn) && !content.colorsOwn[i] {
					content.colors[i] = ""
				}
			}
			for i := range content.sizes {
				if i < len(content.sizesOwn) && !content.sizesOwn[i] {
					content.sizes[i] = num{}
				}
			}
		}
		content.numbers = p.autoNumber(shape)
		field := ""
		if strings.TrimSpace(content.text) == "*" {
			if atom, ok := p.first(textbox.body, rtDateTime); ok && len(atom.body) >= 5 && atom.body[4] <= 12 {
				field = "datetime" + strconv.Itoa(int(atom.body[4])+1)
			} else if _, ok := p.first(textbox.body, rtSlideNumber); ok {
				field = "slidenum"
			}
		}
		tabSize := content.tabSize
		if !tabSize.ok && strings.Contains(content.text, "\t") && len(content.tabs) == 0 {
			tabSize = some(288)
		}
		out = append(out, textBox{
			content: *content, box: place, rotation: rotation, flipH: flipH, flipV: flipV,
			fill: fill, line: line, dash: dash, pattern: pattern, back: back, paint: paint,
			anchor: anchor, preset: preset, autoFit: autoFit, fitShape: fitShape, wrap: wrap,
			insets: insetsOf(properties), lineWidth: p.lineWidth(properties, space), tabSize: tabSize,
			head: lineEnd(properties, 464, 466, 467), tail: lineEnd(properties, 465, 468, 469),
			field: field, placeholder: placeholder, path: path, adjust: adjust,
		})
	})
	return out
}

// wordArt reads a shape that draws its words as a picture (WordArt): they print
// as text of the same font and colour, as large as the shape holds.
// shortcut: the path the words follow is not drawn.
func (p *ppt) wordArt(shape record, fallback int, space *groupSpace) (textBox, bool) {
	children := split(shape.body)
	sp, ok := child(children, rtSpShape)
	if !ok || !isWordArt(sp.inst) {
		return textBox{}, false
	}
	fopt, ok := child(children, rtFopt)
	if !ok {
		return textBox{}, false
	}
	properties, complex := foptProperties(fopt), odraw.Complex(odraw.Record{Kind: fopt.typ, Instance: fopt.inst, Body: fopt.body})
	name := func(id int) string {
		s, _, _ := strings.Cut(cfb.UTF16(complex[id]), "\x00")
		return s
	}
	words := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(name(192), "\r\n", "\r"), "\n", "\r"))
	if words == "" || len(words) > 4000 {
		return textBox{}, false
	}
	place := p.anchor(children, fallback, space, 1)
	lines := strings.Split(words, "\r")
	widest := 1.0
	for _, line := range lines {
		width := 0.0
		for _, c := range line {
			width += characterWidth(c, 1)
		}
		widest = math.Max(widest, width*1.1)
	}
	size := int(math.Min(float64(place.width)/widest, float64(place.height)/(8*1.2*float64(len(lines)))))
	fill, _, _, _, _, _ := p.shapeStyle(properties, complex)
	look := run{text: words, size: min(max(size, 1), 400), color: fill, face: name(197),
		bold: onOff(properties[255]&0x20 != 0), italic: onOff(properties[255]&0x10 != 0)}
	content := textContent{text: words, runs: []run{look}}
	for range lines {
		content.aligns = append(content.aligns, "ctr")
	}
	turn, flipH, flipV := p.transform(children, properties)
	rotation, flipH, flipV := combineTransform(turn, flipH, flipV, space)
	return textBox{content: content, box: place, rotation: rotation, flipH: flipH, flipV: flipV,
		preset: "rect", anchor: "ctr", insets: [4]num{some(0), some(0), some(0), some(0)}}, true
}

// isWordArt tells whether a kind of shape is one of the text shapes.
func isWordArt(kind int) bool { return kind >= 24 && kind <= 31 || kind >= 136 && kind <= 175 }

// insetsOf reads the four insets of a text body, in the units of drawings.
func insetsOf(properties map[int]int) [4]num {
	var insets [4]num
	for i, id := range []int{129, 130, 131, 132} {
		if v, ok := properties[id]; ok {
			insets[i] = some(int(int32(v))) // an inset may be negative
		}
	}
	return insets
}

func centred(content *textContent) bool {
	for _, align := range content.aligns {
		if align != "ctr" {
			return false
		}
	}
	return len(content.aligns) > 0
}

func rightAligned(content *textContent) bool {
	for _, align := range content.aligns {
		if align != "r" {
			return false
		}
	}
	return len(content.aligns) > 0
}

// characterWidth estimates how wide one character prints, in the units of
// drawings.
func characterWidth(c rune, size int) float64 {
	var factor float64
	switch {
	case c == ' ' || strings.ContainsRune("ilIjtfr.,:;'|!", c):
		factor = 0.28
	case strings.ContainsRune("MW@%&", c):
		factor = 0.85
	case c > 0x2FF && (c < 0x1E00 || c > 0x1FFF): // all but Greek and Vietnamese
		factor = 1
	case unicode.IsUpper(c):
		factor = 0.65
	default:
		factor = 0.5
	}
	return float64(size) * 8 * factor
}

// runsOf gives the runs of a text, or its whole text as one run.
func runsOf(content *textContent) []run {
	if len(content.runs) == 0 {
		return []run{{text: content.text}}
	}
	return content.runs
}

// unwrappedWidth estimates the width PowerPoint gives text that does not wrap.
func unwrappedWidth(content *textContent) int {
	line, widest := 0.0, 0.0
	for _, r := range runsOf(content) {
		size := r.size
		if size == 0 {
			size = 18
		}
		for _, c := range r.text {
			if c == '\r' || c == '\n' {
				widest, line = math.Max(widest, line), 0
				continue
			}
			line += characterWidth(c, size)
		}
	}
	widest = math.Max(widest, line)
	return mul((widest + 2*57.6) * 1.15)
}

// wrappedHeight estimates the height PowerPoint gives text that wraps: the insets
// are in the units of drawings already, but a text body keeps them in EMUs.
func wrappedHeight(content *textContent, width int, insets [4]num) int {
	units := func(n num, d float64) float64 {
		if !n.ok {
			return d
		}
		return float64(n.v) * 576 / 914400
	}
	room := math.Max(1, float64(width)-units(insets[0], 57.6)-units(insets[2], 57.6))
	lines := [][2]float64{{0, 18}}
	for _, r := range runsOf(content) {
		size := r.size
		if size == 0 {
			size = 18
		}
		for _, c := range r.text {
			if c == '\r' || c == '\n' {
				lines = append(lines, [2]float64{0, float64(size)})
				continue
			}
			last := &lines[len(lines)-1]
			last[0] += characterWidth(c, size)
			last[1] = math.Max(last[1], float64(size))
		}
	}
	tall := 0.0
	for _, line := range lines {
		tall += math.Max(1, math.Ceil(line[0]/room)) * line[1] * 8 * 1.15
	}
	return mul(tall + units(insets[1], 29.5) + units(insets[3], 29.5))
}
