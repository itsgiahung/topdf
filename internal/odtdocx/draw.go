package odtdocx

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	_ "image/gif" // sizes, for crops
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"github.com/itsgiahung/topdf/internal/odraw"
)

// spot is where a drawing stands: x and y from the place its anchor names, a
// size, and how it is turned.
type spot struct {
	x, y, w, h float64
	rot        int // in 1/60000 of a degree, clockwise
	flip       bool
}

// frame writes a picture, a text box, a drawn shape or a group. host is what is
// anchored: n itself, or the group that it is in.
func (d *doc) frame(n, host *node) (string, error) {
	if err := d.tick(); err != nil {
		return "", err
	}
	props := d.merged("graphic", cmp.Or(n.a("draw:style-name"), n.a("presentation:style-name")), n.name != "frame")
	if n == host {
		if xml, err := d.outline(n, props); xml != "" || err != nil {
			return xml, err
		}
	}
	at := spotOf(n)
	var graphic string
	var err error
	switch n.name {
	case "g":
		var b strings.Builder
		for _, k := range n.kids {
			switch k.name {
			case "#text", "title", "desc", "glue-point":
				continue
			}
			xml, err := d.frame(k, host)
			if err != nil {
				return "", err
			}
			b.WriteString(xml)
		}
		if n == host && (n.a("text:anchor-type") == "as-char" || n.a("text:anchor-type") == "") {
			// The group stands in a line, but its shapes hang on the paragraph;
			// an empty one of the same size keeps their room in the line.
			for _, k := range n.kids {
				in := spotOf(k)
				at.w, at.h = max(at.w, in.x+in.w), max(at.h, in.y+in.h)
			}
			return d.anchor(n, host, props, at, blank(at)) + b.String(), nil
		}
		return b.String(), nil
	case "frame":
		if box := n.kid("text-box"); box != nil {
			graphic, err = d.shape(n, box, props, &at)
			break
		}
		// More than one picture means the same one in several kinds.
		for _, img := range n.kidsOf("image") {
			if graphic = d.picture(img.a("xlink:href"), props, at); graphic != "" {
				break
			}
		}
		if graphic == "" {
			graphic = d.object(n.kid("object"), props, at)
		}
	case "control":
		graphic, err = d.control(n, at)
	default:
		graphic, err = d.shape(n, n, props, &at)
	}
	if err != nil {
		return "", err
	}
	if graphic == "" { // nothing that can be shown, but the text keeps clear of it
		graphic = blank(at)
	}
	return d.anchor(n, host, props, at, graphic), nil
}

// blank is a shape that cannot be seen.
func blank(at spot) string {
	return shapeXML(at, `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln><a:noFill/></a:ln>`, "")
}

// spotOf reads the place and the size.
func spotOf(n *node) spot {
	pt := func(key string) float64 {
		v, _ := length(n.a(key))
		return max(min(v, 5000), -5000)
	}
	at := spot{x: pt("svg:x"), y: pt("svg:y"), w: max(pt("svg:width"), 0), h: max(pt("svg:height"), 0)}
	if n.a("svg:x1") != "" { // a line
		x1, y1, x2, y2 := pt("svg:x1"), pt("svg:y1"), pt("svg:x2"), pt("svg:y2")
		return spot{x: min(x1, x2), y: min(y1, y2), w: math.Abs(x2 - x1), h: math.Abs(y2 - y1), flip: (x2 > x1) != (y2 > y1)}
	}
	// "rotate (0.52) translate (2cm 3cm)": turned about its corner, then moved
	for f := range strings.SplitSeq(n.a("draw:transform"), ")") {
		name, args, _ := strings.Cut(f, "(")
		v := strings.FieldsFunc(args, func(r rune) bool { return r == ' ' || r == ',' })
		if len(v) == 0 {
			continue
		}
		switch strings.TrimSpace(name) {
		case "rotate":
			var a float64
			if _, err := fmt.Sscan(v[0], &a); err != nil || !(math.Abs(a) <= 100) { // or no number
				continue
			}
			sin, cos := math.Sincos(a)
			cx, cy := at.x+at.w/2, at.y+at.h/2
			cx, cy = cx*cos+cy*sin, cy*cos-cx*sin
			at.x, at.y = cx-at.w/2, cy-at.h/2
			at.rot -= int(math.Round(a * 180 / math.Pi * 60000))
		case "translate":
			dx, _ := length(v[0])
			at.x += dx
			if len(v) > 1 {
				dy, _ := length(v[1])
				at.y += dy
			}
		}
	}
	return at
}

// xfrm writes the place of a shape within its own drawing.
func (at spot) xfrm() string {
	attrs := ""
	if at.rot != 0 {
		attrs = fmt.Sprintf(` rot="%d"`, (at.rot%21600000+21600000)%21600000)
	}
	if at.flip {
		attrs += ` flipV="1"`
	}
	return fmt.Sprintf(`<a:xfrm%s><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, attrs, emu(at.w), emu(at.h))
}

// object gives the picture that stands for an embedded object.
func (d *doc) object(obj, props *node, at spot) string {
	href := strings.TrimPrefix(obj.a("xlink:href"), "./")
	if href == "" {
		return ""
	}
	return d.picture("ObjectReplacements/"+href, props, at)
}

// picture writes a picture of the file; one from anywhere else is not fetched.
func (d *doc) picture(href string, props *node, at spot) string {
	href = strings.TrimPrefix(strings.ReplaceAll(href, `\`, "/"), "./")
	id, known := d.out.Known(href)
	clip := strings.HasPrefix(props.a("fo:clip"), "rect(") && strings.ContainsAny(props.a("fo:clip"), "123456789")
	var data []byte
	if !known || clip {
		data, _ = d.f.Part(href)
		d.work -= len(data) >> 12
	}
	if !known {
		if len(data) == 0 {
			return ""
		}
		id = d.out.Picture(href, data)
	}
	if id == "" || at.w <= 0 || at.h <= 0 {
		return ""
	}
	crop := ""
	if clip {
		crop = cropOf(props.a("fo:clip"), data)
	}
	n := d.out.ID()
	return fmt.Sprintf(`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic>`+
		`<pic:nvPicPr><pic:cNvPr id="%d" name="Picture %d"/><pic:cNvPicPr/></pic:nvPicPr>`+
		`<pic:blipFill><a:blip r:embed="%s"/>%s<a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr>%s<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>%s</pic:spPr></pic:pic></a:graphicData></a:graphic>`,
		n, n, id, crop, at.xfrm(), border1(props))
}

// cropOf turns "rect(0cm, 1cm, 0cm, 0cm)", top right bottom left, into shares
// of the picture.
func cropOf(clip string, data []byte) string {
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width < 1 || size.Height < 1 {
		return ""
	}
	// shortcut: 96 dots to an inch; read the density of the picture if crops
	// come out wrong
	high, wide := float64(size.Height)*0.75, float64(size.Width)*0.75
	var cut [4]int
	for i, v := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(clip, "rect("), ")"), ",") {
		if pt, ok := length(v); ok && i < 4 {
			cut[i] = int(max(min(pt/[2]float64{high, wide}[i%2], 0.95), 0) * 100000)
		}
	}
	if cut[0]+cut[2] >= 100000 || cut[1]+cut[3] >= 100000 {
		return ""
	}
	return fmt.Sprintf(`<a:srcRect l="%d" t="%d" r="%d" b="%d"/>`, cut[3], cut[0], cut[1], cut[2])
}

// border1 gives the line around a frame. One that has not the same on all sides
// gets that of the top.
func border1(props *node) string {
	var sides [4]border
	readBox(props, &sides)
	if b := sides[0]; b.kind != "" {
		return fmt.Sprintf(`<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill></a:ln>`, emu(max(b.w, 0.25)), cmp.Or(b.color, "000000"))
	}
	return `<a:ln><a:noFill/></a:ln>`
}

// shape writes a text box or a drawn shape. text holds its paragraphs.
func (d *doc) shape(n, text, props *node, at *spot) (string, error) {
	grows := false
	if pt, ok := length(text.a("fo:min-height")); ok {
		at.h, grows = max(at.h, min(pt, 1584)), true
	} else if text == n && props.a("draw:auto-grow-height") == "true" {
		grows = true
	}
	if pt, ok := length(text.a("fo:min-width")); ok {
		at.w = max(at.w, min(pt, 1584))
	}
	var b strings.Builder
	switch {
	case n.name == "line", n.name == "connector", n.name == "measure":
		b.WriteString(`<a:prstGeom prst="line"><a:avLst/></a:prstGeom>`)
	case n.name == "ellipse", n.name == "circle":
		b.WriteString(`<a:prstGeom prst="ellipse"><a:avLst/></a:prstGeom>`)
	default:
		prst := "rect"
		if g := n.kid("enhanced-geometry"); g != nil {
			prst = presetOf(g.a("draw:type"))
		}
		fmt.Fprintf(&b, `<a:prstGeom prst="%s"><a:avLst/></a:prstGeom>`, prst)
	}
	b.WriteString(d.fill(n, props))
	if stroke := props.a("draw:stroke"); n.name == "frame" {
		b.WriteString(border1(props))
	} else if col := color(props.a("svg:stroke-color")); stroke == "none" {
		b.WriteString(`<a:ln><a:noFill/></a:ln>`)
	} else {
		width, _ := length(props.a("svg:stroke-width"))
		fmt.Fprintf(&b, `<a:ln w="%d"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, emu(max(width, 0.25)), cmp.Or(col, "3465A4"))
		if stroke == "dash" {
			b.WriteString(`<a:prstDash val="dash"/>`)
		}
		for _, end := range [2][2]string{{"start", "head"}, {"end", "tail"}} {
			if props.a("draw:marker-"+end[0]) != "" {
				b.WriteString(`<a:` + end[1] + `End type="triangle"/>`)
			}
		}
		b.WriteString(`</a:ln>`)
	}
	pad := padding(props)
	words := ""
	for _, k := range text.kids {
		if k.name == "#text" || k.name == "enhanced-geometry" || k.name == "title" || k.name == "desc" || k.name == "glue-point" {
			continue
		}
		body, err := d.apart(&node{kids: textOf(text)}, at.w-pad[0]-pad[2])
		if err != nil {
			return "", err
		}
		words = `<wps:txbx><w:txbxContent>` + string(body) + `</w:txbxContent></wps:txbx>`
		break
	}
	words += bodyPr(props, pad, grows)
	return shapeXML(*at, b.String(), words), nil
}

// padding gives the room inside a shape: left, top, right, bottom.
func padding(props *node) (pad [4]float64) {
	for i, side := range [4]string{"left", "top", "right", "bottom"} {
		pad[i], _ = length(props.a("fo:padding"))
		if pt, ok := length(props.a("fo:padding-" + side)); ok {
			pad[i] = pt
		}
	}
	return pad
}

func bodyPr(props *node, pad [4]float64, grows bool) string {
	anchor := "t"
	switch props.a("draw:textarea-vertical-align") {
	case "middle":
		anchor = "ctr"
	case "bottom":
		anchor = "b"
	}
	fit := ""
	if grows {
		fit = "<a:spAutoFit/>"
	}
	return fmt.Sprintf(`<wps:bodyPr anchor="%s" lIns="%d" tIns="%d" rIns="%d" bIns="%d">%s</wps:bodyPr>`,
		anchor, emu(pad[0]), emu(pad[1]), emu(pad[2]), emu(pad[3]), fit)
}

// textOf gives the blocks of text in a shape.
func textOf(n *node) (out []*node) {
	for _, k := range n.kids {
		switch k.name {
		case "#text", "enhanced-geometry", "title", "desc", "glue-point":
		default:
			out = append(out, k)
		}
	}
	return out
}

func shapeXML(at spot, looks, words string) string {
	if words == "" {
		words = "<wps:bodyPr/>"
	}
	return `<a:graphic><a:graphicData uri="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"><wps:wsp><wps:cNvSpPr/><wps:spPr>` +
		at.xfrm() + looks + `</wps:spPr>` + words + `</wps:wsp></a:graphicData></a:graphic>`
}

// fill gives the inside of a shape or a box.
func (d *doc) fill(n, props *node) string {
	col := color(props.a("draw:fill-color"))
	switch props.a("draw:fill") {
	case "none":
		return `<a:noFill/>`
	case "solid", "hatch", "gradient":
	default:
		if n.name == "frame" {
			col = ""
		}
	}
	col = cmp.Or(col, color(props.a("fo:background-color")))
	if col == "" && n.name != "frame" {
		col = "729FCF" // LibreOffice leaves its usual look out of its files
	}
	if col == "" || n.name == "line" || n.name == "connector" || n.name == "measure" {
		return `<a:noFill/>`
	}
	alpha := ""
	if k, ok := percent(props.a("draw:opacity")); ok && k < 1 {
		alpha = fmt.Sprintf(`<a:alpha val="%d"/>`, int(max(k, 0)*100000))
	}
	return `<a:solidFill><a:srgbClr val="` + col + `">` + alpha + `</a:srgbClr></a:solidFill>`
}

// presetOf gives the shape of Word for a draw:type.
func presetOf(kind string) string {
	if name, ok := strings.CutPrefix(kind, "ooxml-"); ok {
		if name != "" && strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == "" {
			return name
		}
		return "rect"
	}
	if id, ok := strings.CutPrefix(kind, "mso-spt"); ok {
		return cmp.Or(odraw.Presets[num(id, 0)], "rect")
	}
	switch kind {
	case "ellipse":
		return "ellipse"
	case "round-rectangle":
		return "roundRect"
	case "triangle":
		return "triangle"
	case "right-triangle":
		return "rtTriangle"
	case "diamond":
		return "diamond"
	case "pentagon":
		return "homePlate"
	case "hexagon":
		return "hexagon"
	case "octagon":
		return "octagon"
	case "star5":
		return "star5"
	case "star4":
		return "star4"
	case "star6":
		return "star6"
	case "star8":
		return "star8"
	case "right-arrow":
		return "rightArrow"
	case "left-arrow":
		return "leftArrow"
	case "up-arrow":
		return "upArrow"
	case "down-arrow":
		return "downArrow"
	case "left-right-arrow":
		return "leftRightArrow"
	case "up-down-arrow":
		return "upDownArrow"
	case "chevron":
		return "chevron"
	case "cylinder":
		return "can"
	case "cube":
		return "cube"
	case "cloud":
		return "cloud"
	case "cross":
		return "plus"
	case "heart":
		return "heart"
	case "moon":
		return "moon"
	case "sun":
		return "sun"
	case "plaque":
		return "plaque"
	case "frame":
		return "frame"
	case "quad-arrow":
		return "quadArrow"
	case "circular-arrow":
		return "circularArrow"
	case "left-brace":
		return "leftBrace"
	case "right-brace":
		return "rightBrace"
	case "can":
		return "can"
	case "flowchart-decision":
		return "flowChartDecision"
	case "flowchart-process":
		return "flowChartProcess"
	case "flowchart-data":
		return "flowChartInputOutput"
	case "flowchart-predefined-process":
		return "flowChartPredefinedProcess"
	case "flowchart-document":
		return "flowChartDocument"
	case "flowchart-terminator":
		return "flowChartTerminator"
	case "bent-arrow":
		return "bentArrow"
	case "notched-right-arrow":
		return "notchedRightArrow"
	case "striped-right-arrow":
		return "stripedRightArrow"
	case "line":
		return "line"
	}
	return "rect"
}

// anchor places a drawing in the text or on the page.
func (d *doc) anchor(n, host, props *node, at spot, graphic string) string {
	id := d.out.ID()
	size := fmt.Sprintf(`<wp:extent cx="%d" cy="%d"/>`, emu(at.w), emu(at.h))
	docPr := fmt.Sprintf(`<wp:docPr id="%d" name="Object %d"/>`, id, id)
	kind := host.a("text:anchor-type")
	if n == host && (kind == "as-char" || kind == "") {
		return `<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0">` + size + docPr + graphic + `</wp:inline></w:drawing></w:r>`
	}
	if n != host {
		props = d.merged("graphic", host.a("draw:style-name"), true)
	}
	fromH, fromV := "column", "paragraph"
	if kind == "page" {
		fromH, fromV = "page", "page"
	}
	switch props.a("style:horizontal-rel") {
	case "page", "page-start-margin":
		fromH = "page"
	case "page-content":
		fromH = "margin"
	}
	switch props.a("style:vertical-rel") {
	case "page":
		fromV = "page"
	case "page-content":
		fromV = "margin"
	}
	posH := fmt.Sprintf(`<wp:posOffset>%d</wp:posOffset>`, emu(at.x))
	posV := fmt.Sprintf(`<wp:posOffset>%d</wp:posOffset>`, emu(at.y))
	if n == host {
		switch v := props.a("style:horizontal-pos"); v {
		case "left", "center", "right", "inside", "outside":
			posH = `<wp:align>` + v + `</wp:align>`
		}
		switch v := props.a("style:vertical-pos"); {
		case v == "top" && fromV == "paragraph":
			posV = `<wp:posOffset>0</wp:posOffset>`
		case (v == "top" || v == "bottom") && fromV != "paragraph":
			posV = `<wp:align>` + v + `</wp:align>`
		case v == "middle" && fromV != "paragraph":
			posV = `<wp:align>center</wp:align>`
		}
	}
	wrap, behind := `<wp:wrapSquare wrapText="bothSides"/>`, 0
	switch v := props.a("style:wrap"); v {
	case "none":
		wrap = `<wp:wrapTopAndBottom/>`
	case "left", "right":
		wrap = `<wp:wrapSquare wrapText="` + v + `"/>`
	case "biggest", "dynamic":
		wrap = `<wp:wrapSquare wrapText="largest"/>`
	case "run-through":
		wrap = `<wp:wrapNone/>`
		if props.a("style:run-through") == "background" {
			behind = 1
		}
	}
	dist := ""
	all, _ := length(props.a("fo:margin"))
	for _, side := range [4][2]string{{"T", "top"}, {"B", "bottom"}, {"L", "left"}, {"R", "right"}} {
		pt, ok := length(props.a("fo:margin-" + side[1]))
		if !ok {
			pt = all
		}
		dist += fmt.Sprintf(` dist%s="%d"`, side[0], max(emu(pt), 0))
	}
	d.stacked++
	z := d.stacked
	if v := n.a("draw:z-index"); v != "" && n == host {
		z = min(max(num(v, 0), 0), 1e6)*1000 + d.stacked%1000
	}
	return fmt.Sprintf(`<w:r><w:drawing><wp:anchor%s simplePos="0" relativeHeight="%d" behindDoc="%d" locked="0" layoutInCell="1" allowOverlap="1">`+
		`<wp:simplePos x="0" y="0"/><wp:positionH relativeFrom="%s">%s</wp:positionH><wp:positionV relativeFrom="%s">%s</wp:positionV>%s%s%s%s</wp:anchor></w:drawing></w:r>`,
		dist, z, behind, fromH, posH, fromV, posV, size, wrap, docPr, graphic)
}
