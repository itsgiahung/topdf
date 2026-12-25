package drawml

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// sp draws p:sp and p:cxnSp: a shape with a fill, a line, an outline and text.
func (c *Context) sp(n *ooxml.Node, box Box, grp *ooxml.Node) error {
	spPr := n.Kid("spPr")
	box = c.placeOf(spPr.Kid("xfrm"), box)
	style := n.Kid("style")

	outer := c.turned
	c.turned, c.size = c.turned.with(spPr.Kid("xfrm")), box
	fill, filled := c.fill(spPr, style, grp)
	if n.Bool("useBgFill", false) {
		// shortcut: none where the page has a picture, whose part it would show.
		fill, filled = `<a:noFill/>`, false
		if c.back != nil && c.back.Name != "blipFill" {
			fill, filled = c.fillXML(c.back, c.backPh, nil, 0)
		}
	}
	c.turned = outer
	line, lined := c.line(spPr, style, "")
	tx := n.Kid("txBody")
	bp := c.bodyOf(tx)
	// Stacked text is one letter under the other, which the renderer only does
	// as one line for each.
	if strings.HasPrefix(bp.attr("vert"), "wordArtVert") {
		c.stacked = true
		bp.drop("vert")
	}
	c.middle = bp.attr("anchorCtr") == "1"
	text, hasText := c.styledText(tx, c.fontColor(style))
	c.stacked, c.middle = false, false
	if lined && c.unlined(spPr) {
		line, lined = `<a:ln><a:noFill/></a:ln>`, false
	}
	if !filled && !lined && !hasText {
		return nil
	}
	at := c.turned.with(spPr.Kid("xfrm"))
	turn := at.xml()
	over := bp.attr("vertOverflow")
	if d, ok := c.textRect(spPr, box); ok && hasText && (over == "" || over == "overflow") &&
		(bp.attr("vert") == "" || bp.attr("vert") == "horz") {
		if filled || lined {
			c.add(c.anchor(box, `<wps:wsp><wps:cNvSpPr/>`+spFrame(turn, box)+c.geometry(spPr)+fill+line+`</wps:spPr><wps:bodyPr/></wps:wsp>`), "")
		}
		// Text is never mirrored; a shape upside down has its text turned half
		// way round.
		if at.flipH != at.flipV {
			d[0], d[2] = d[2], d[0]
		}
		up := spin{rot: at.rot}
		if at.flipV {
			up.rot = (up.rot + fullTurn/2) % fullTurn
		}
		for i := range d {
			bp.ins[i] += d[i]
		}
		c.spillText(box, up.xml(), text, bp)
		return nil
	}

	var b strings.Builder
	b.WriteString(`<wps:wsp><wps:cNvSpPr/>`)
	b.WriteString(spFrame(turn, box))
	b.WriteString(c.geometry(spPr))
	b.WriteString(fill)
	b.WriteString(line)
	b.WriteString(`</wps:spPr>`)
	if hasText {
		b.WriteString(`<wps:txbx><w:txbxContent>` + text + `</w:txbxContent></wps:txbx>`)
	}
	b.WriteString(bp.xml())
	b.WriteString(`</wps:wsp>`)
	c.add(c.anchor(box, b.String()), "")
	return nil
}

// spFrame is the place of a shape inside its anchor: from its own corner, with
// the turn and the mirrors that the file asks for.
func spFrame(turn string, box Box) string {
	return `<wps:spPr><a:xfrm` + turn + `><a:off x="0" y="0"/><a:ext cx="` + num(max(1, box.W)) + `" cy="` + num(max(1, box.H)) + `"/></a:xfrm>`
}

// pic draws a picture, with its crop, its outline and its shape.
func (c *Context) pic(n *ooxml.Node, box Box) error {
	spPr := n.Kid("spPr")
	box = c.placeOf(spPr.Kid("xfrm"), box)
	blipFill := n.Kid("blipFill")
	// The renderer does not mirror a picture, so its pixels are mirrored here
	// and the crop trades its sides.
	turn := c.turned.with(spPr.Kid("xfrm"))
	id := c.image(blipFill.Kid("blip"), turn.flipH, turn.flipV)
	if id == "" {
		return nil // a picture whose part is missing, or one that is only a link
	}
	crop := srcRect(blipFill.Kid("srcRect"), turn.flipH, turn.flipV)
	line := ""
	if ln, ok := c.line(spPr, nil, ""); ok {
		line = ln
	}
	// A picture in a shape other than a rectangle is a shape filled with it,
	// which is what the renderer cuts to the outline.
	geom := c.geometry(spPr)
	if geom != "" && !strings.HasPrefix(geom, `<a:prstGeom prst="rect"`) {
		if line == "" {
			line = `<a:ln><a:noFill/></a:ln>`
		}
		plain := spin{rot: turn.rot}.xml()
		c.add(c.anchor(box, `<wps:wsp><wps:cNvSpPr/>`+spFrame(plain, box)+geom+`<a:blipFill><a:blip r:embed="`+id+`"/>`+
			crop+`<a:stretch><a:fillRect/></a:stretch></a:blipFill>`+line+`</wps:spPr><wps:bodyPr/></wps:wsp>`), "")
		return nil
	}
	c.add(c.anchor(box, c.pictureXML(box, id, crop, spin{rot: turn.rot}.xml(), line)), "")
	return nil
}

// pictureXML is one picture in an anchor.
func (c *Context) pictureXML(box Box, id, crop, turn, line string) string {
	var b strings.Builder
	b.WriteString(`<pic:pic><pic:nvPicPr><pic:cNvPr id="` + num(int64(c.rel+1)) + `" name="Picture"/><pic:cNvPicPr/></pic:nvPicPr>`)
	b.WriteString(`<pic:blipFill><a:blip r:embed="` + id + `"/>` + crop)
	b.WriteString(`<a:stretch><a:fillRect/></a:stretch></pic:blipFill>`)
	b.WriteString(`<pic:spPr><a:xfrm` + turn + `><a:off x="0" y="0"/><a:ext cx="` + num(max(1, box.W)) +
		`" cy="` + num(max(1, box.H)) + `"/></a:xfrm>`)
	b.WriteString(`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>` + line + `</pic:spPr></pic:pic>`)
	return b.String()
}

// turn gives the rotation and the mirrors of a place, for an a:xfrm.
func (c *Context) turn(x *ooxml.Node) string { return c.turned.with(x).xml() }

func (s spin) xml() string {
	var b strings.Builder
	if s.rot != 0 {
		b.WriteString(` rot="` + num((s.rot+fullTurn)%fullTurn) + `"`)
	}
	if s.flipH {
		b.WriteString(` flipH="1"`)
	}
	if s.flipV {
		b.WriteString(` flipV="1"`)
	}
	return b.String()
}

const fullTurn = 360 * 60000

// spin is a rotation, in 1/60000 of a degree, after mirrors.
type spin struct {
	rot          int64
	flipH, flipV bool
}

// with adds the turn of something inside: a mirror around it reverses its sense.
func (s spin) with(x *ooxml.Node) spin {
	rot := x.Int("rot", 0) % fullTurn
	if s.flipH != s.flipV {
		rot = -rot
	}
	return spin{(s.rot + rot) % fullTurn, s.flipH != x.Bool("flipH", false), s.flipV != x.Bool("flipV", false)}
}

// frame draws what a p:graphicFrame holds: a table, a chart, a picture or the
// preview of another object.
func (c *Context) frame(n *ooxml.Node, box Box) error {
	box = place(n.Kid("xfrm"), box)
	gd := n.Kid("graphic", "graphicData")
	uri := gd.Attr("uri")
	switch {
	case strings.HasSuffix(uri, "/table"):
		return c.table(gd.Kid("tbl"), box)
	case strings.HasSuffix(uri, "/chart"):
		return c.chart(n, gd, box)
	case strings.HasSuffix(uri, "/ole"), strings.HasSuffix(uri, "/picture"):
		return c.preview(n, box)
	}
	return nil // a diagram: the caller reads the drawing part
}

// preview draws the picture that stands for an embedded object.
func (c *Context) preview(n *ooxml.Node, box Box) error {
	for _, k := range n.Kid("graphic", "graphicData").Kids {
		pic := k
		if k.Name == "oleObj" || k.Name == "AlternateContent" {
			pic = k.Kid("pic")
		}
		if pic != nil && pic.Name == "pic" {
			return c.pic(pic, box)
		}
		if id := k.Attr("spid"); id != "" {
			c.oldPreview(id, box)
		}
	}
	return nil
}

// oldPreview draws the picture that the VML drawing of the slide has for an
// object, as PowerPoint 2007 wrote it.
func (c *Context) oldPreview(id string, box Box) {
	for _, r := range c.Rels {
		if r.Type != "vmlDrawing" {
			continue
		}
		root, err := c.File.XML(r.Target)
		if err != nil {
			continue // VML need not be XML
		}
		rels, _ := c.File.Rels(r.Target)
		for _, s := range root.All("shape") {
			image := rels[s.Kid("imagedata").RID("relid")].Target
			if s.Attr("id") != id || image == "" {
				continue
			}
			if data, err := c.File.Part(image); err == nil && len(data) > 0 {
				if pic := c.Doc.Picture(image, data); pic != "" {
					c.add(c.anchor(box, c.pictureXML(box, pic, "", "", "")), "")
				}
			}
			return
		}
	}
}

// Picture puts the picture of a part at a place.
func (c *Context) Picture(part string, box Box) (runs string) {
	data, err := c.File.Part(part)
	if err != nil || len(data) == 0 {
		return ""
	}
	id := c.Doc.Picture(part, data)
	if id == "" {
		return ""
	}
	c.buf.Reset()
	c.add(c.anchor(box, c.pictureXML(box, id, "", "", "")), "")
	return c.buf.String()
}
