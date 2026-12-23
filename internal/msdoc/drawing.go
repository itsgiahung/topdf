package msdoc

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/itsgiahung/topdf/internal/odraw"
)

// picture keeps a picture and gives the graphic that shows it.
func (o *writer) picture(data []byte, kind string, width, height int, cut crop) string {
	pic := o.pic(data, kind, [4]int{0, 0, width * twip, height * twip}, cut)
	if pic == "" {
		return ""
	}
	return `<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">` + pic + `</a:graphicData></a:graphic>`
}

// pic shows a picture at a place: left, top, width and height.
func (o *writer) pic(data []byte, kind string, at [4]int, cut crop) string {
	if data == nil {
		return ""
	}
	name := o.media[string(data)]
	if name == "" {
		name = fmt.Sprintf("media/image%d.%s", len(o.media)+1, kind)
		o.media[string(data)] = name
		o.files["word/"+name] = data
	}
	return fmt.Sprintf(`<pic:pic><pic:nvPicPr><pic:cNvPr id="0" name=""/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="%s"/>%s<a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic>`,
		o.link("image", name), cut.xml(), at[0], at[1], at[2], at[3])
}

var (
	dashes = [11]string{"", "sysDash", "sysDot", "sysDashDot", "sysDashDotDot", "dot", "dash", "lgDash", "dashDot", "lgDashDot", "lgDashDotDot"}
	heads  = [6]string{"", "triangle", "stealth", "diamond", "oval", "arrow"}
)

// graphic draws a floating picture, a shape or a group at a place: left, top,
// width and height. It gives "" for what cannot be drawn.
func (d *doc) graphic(id int, s shape, at [4]int, depth int) string {
	o := &d.out
	d.spend(64)
	if s.picture > 0 && s.picture <= len(o.store) {
		data, kind := odraw.Stored(o.store[s.picture-1], d.main)
		d.spend(len(data) / 2)
		if pic := o.pic(data, kind, at, s.cut); pic != "" {
			return pic
		}
	}
	if len(s.parts) > 0 {
		name := "wpg:grpSp"
		if depth == 0 {
			name = "wpg:wgp"
		}
		// The places in a group are in units of its own, too coarse to pass on.
		scale := func(v, side int) int {
			return int(int64(v) * int64(at[side+2]) / int64(max(s.units[side+2]-s.units[side], 1)))
		}
		var inner strings.Builder
		for _, p := range s.parts {
			box := p.shape.place
			inner.WriteString(d.graphic(p.id, p.shape, [4]int{at[0] + scale(box[0]-s.units[0], 0), at[1] + scale(box[1]-s.units[1], 1),
				scale(box[2]-box[0], 0), scale(box[3]-box[1], 1)}, depth+1))
		}
		place := fmt.Sprintf(`x="%d" y="%d"/><a:%%s cx="%d" cy="%d"/>`, at[0], at[1], at[2], at[3])
		return `<` + name + `><wpg:cNvGrpSpPr/><wpg:grpSpPr><a:xfrm><a:off ` + fmt.Sprintf(place, "ext") + `<a:chOff ` + fmt.Sprintf(place, "chExt") +
			`</a:xfrm></wpg:grpSpPr>` + inner.String() + `</` + name + `>`
	}
	body, isBox := "", false
	if at, found := o.boxes[id]; found && s.hasText {
		delete(o.boxes, id) // shown once, even when it holds itself
		fields := o.fields
		o.fields = nil
		body, isBox = `<wps:txbx><w:txbxContent>`+d.blocks(at[0], at[1]-1)+`</w:txbxContent></wps:txbx>`, true
		o.fields = fields
	}
	preset := odraw.Presets[s.kind]
	if s.kind >= 136 && s.kind <= 175 { // letters drawn as a shape
		preset = ""
	}
	if s.kind == 202 || preset == "" && isBox {
		preset = "rect"
	}
	if preset == "" && s.path == nil {
		return ""
	}
	line := s.kind == 20 || s.kind >= 32 && s.kind <= 40
	fill := "<a:noFill/>"
	if s.fill != "" && s.kind != 19 && !line {
		fill = `<a:solidFill><a:srgbClr val="` + s.fill + `"/></a:solidFill>`
	}
	stroke := "<a:noFill/>"
	if s.line != "" {
		stroke = `<a:solidFill><a:srgbClr val="` + s.line + `"/></a:solidFill>`
		if s.dash > 0 && s.dash < len(dashes) {
			stroke += `<a:prstDash val="` + dashes[s.dash] + `"/>`
		}
		for i, end := range s.ends {
			if end > 0 && end < len(heads) {
				stroke += `<a:` + [2]string{"head", "tail"}[i] + `End type="` + heads[end] + `"/>`
			}
		}
	}
	outline := `<a:prstGeom prst="` + preset + `"><a:avLst/></a:prstGeom>`
	if s.path != nil {
		d.spend(len(s.path.Steps))
		outline = s.path.XML(s.fill != "")
	}
	turned := ""
	if !isBox {
		if s.turn != 0 {
			turned += fmt.Sprintf(` rot="%d"`, s.turn)
		}
		if s.flags&0x40 != 0 {
			turned += ` flipH="1"`
		}
		if s.flags&0x80 != 0 {
			turned += ` flipV="1"`
		}
		// Near a quarter turn the file keeps the box as it looks.
		if quarter := s.turn % 10800000; quarter >= 2700000 && quarter < 8100000 {
			at = [4]int{at[0] + (at[2]-at[3])/2, at[1] + (at[3]-at[2])/2, at[3], at[2]}
		}
	}
	return fmt.Sprintf(`<wps:wsp><wps:cNvSpPr/><wps:spPr><a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>%s%s<a:ln w="%d">%s</a:ln></wps:spPr>%s<wps:bodyPr%s/></wps:wsp>`,
		turned, at[0], at[1], at[2], at[3], outline, fill, cmp.Or(s.width, 9525), stroke, body, strings.Join(s.insets[:], ""))
}

func (o *writer) drawing(graphic string, width, height int) string {
	if graphic == "" || width <= 0 || height <= 0 {
		return ""
	}
	o.id++
	return fmt.Sprintf(`<w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name=""/>%s</wp:inline></w:drawing>`,
		width*twip, height*twip, o.id, graphic)
}

func (d *doc) floating(a anchor) string {
	o := &d.out
	s, ok := o.shapes[a.id]
	width, height := a.right-a.left, a.bottom-a.top
	if !ok || width < 0 || height < 0 {
		return ""
	}
	// Held to its character across and to its line down, at no distance, is how
	// a drawing that stands in the text like a letter is kept: it takes room.
	inline := s.relH == 4 && s.relV == 4 && a.left == 0 && a.top == 0
	uri := "http://schemas.microsoft.com/office/word/2010/wordprocessingShape"
	graphic := d.graphic(a.id, s, [4]int{0, 0, width * twip, height * twip}, 0)
	switch {
	case s.picture > 0 && strings.HasPrefix(graphic, "<pic"):
		uri = "http://schemas.openxmlformats.org/drawingml/2006/picture"
	case len(s.parts) > 0:
		uri = "http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"
	case graphic == "" && inline: // not drawn, but its room is kept
		graphic = d.graphic(a.id, shape{kind: 1}, [4]int{0, 0, width * twip, height * twip}, 0)
	}
	if graphic == "" {
		return ""
	}
	graphic = `<a:graphic><a:graphicData uri="` + uri + `">` + graphic + `</a:graphicData></a:graphic>`
	width, height = max(width, 1), max(height, 1)
	if inline {
		return o.drawing(graphic, width, height)
	}
	o.id++
	behind := a.flags >> 14 & 1
	wrap := map[int]string{0: `<wp:wrapSquare wrapText="bothSides"/>`, 1: "<wp:wrapTopAndBottom/>", 3: "<wp:wrapNone/>"}[a.flags>>5&15]
	if wrap == "" {
		wrap = `<wp:wrapSquare wrapText="bothSides"/>`
	}
	// position counts from what the anchor names unless the shape says more.
	position := func(rel, align, offset int, from []string, names []string) string {
		at := from[0]
		if rel > 0 && rel <= len(from[1:]) {
			at = from[rel]
		}
		if align > 1 && align-2 < len(names) {
			return fmt.Sprintf(`relativeFrom="%s"><wp:align>%s</wp:align>`, at, names[align-2])
		}
		return fmt.Sprintf(`relativeFrom="%s"><wp:posOffset>%d</wp:posOffset>`, at, offset*twip)
	}
	across := position(s.relH, s.alignH, a.left,
		[]string{[4]string{"margin", "page", "column", "column"}[a.flags>>1&3], "margin", "page", "column", "character"},
		[]string{"left", "center", "right", "inside", "outside"})
	down := position(s.relV, s.alignV, a.top,
		[]string{[4]string{"margin", "page", "paragraph", "paragraph"}[a.flags>>3&3], "margin", "page", "paragraph", "line"},
		[]string{"top", "center", "bottom", "inside", "outside"})
	return fmt.Sprintf(`<w:drawing><wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="%d" behindDoc="%d" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/>`+
		`<wp:positionH %s</wp:positionH><wp:positionV %s</wp:positionV>`+
		`<wp:extent cx="%d" cy="%d"/>%s<wp:docPr id="%d" name=""/>%s</wp:anchor></w:drawing>`,
		s.order, behind, across, down, width*twip, height*twip, wrap, o.id, graphic)
}
