package odppptx

import (
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// page draws one page of the deck: the background of the paper, the objects of
// the master page, then those of the page itself.
type page struct {
	d      *doc
	s      *outSlide
	page   *nd
	master *nd
	disp   chain // drawing-page properties: the page over its master
	number int
}

// render draws one page into a slide.
func (d *doc) render(n *nd, number int) error {
	p := &page{d: d, s: &outSlide{hidden: d.isHidden(number - 1)}, page: n, number: number}
	p.master = d.masterOf(n)
	p.disp = append(chain{}, d.chain(n.a("draw:style-name"))...)
	p.disp = append(p.disp, d.chain(p.master.a("draw:style-name"))...)
	var bg strings.Builder
	if err := p.background(&bg); err != nil {
		return err
	}
	if p.master != nil &&
		p.disp.get("drawing-page-properties", "presentation:background-objects-visible") != "false" {
		for _, k := range p.master.kids {
			if err := p.masterObject(k); err != nil {
				return err
			}
		}
	}
	for _, k := range n.kids {
		if k.name == "notes" || k.name == "settings" {
			continue
		}
		if err := p.element(k); err != nil {
			return err
		}
	}
	p.s.bg = bg.String()
	d.deck.slides = append(d.deck.slides, p.s)
	return nil
}

// masterObject draws what a master page puts behind its pages. Its placeholders
// are not drawn: only a header, a footer, a date and a page number can show, and
// only where the page asks for them.
func (p *page) masterObject(n *nd) error {
	if cls := n.a("presentation:class"); cls != "" {
		if p.disp.get("drawing-page-properties", "presentation:display-"+cls) != "true" {
			return nil
		}
	}
	return p.element(n)
}

// element draws one node of a page or of its master.
func (p *page) element(n *nd) error {
	if p.d.work++; p.d.work > maxWork {
		return ooxml.ErrTooBig
	}
	switch n.name {
	case "frame":
		return p.frame(n)
	case "g":
		for _, k := range n.kids {
			if err := p.element(k); err != nil {
				return err
			}
		}
	case "custom-shape", "rect", "ellipse", "circle", "line", "polyline",
		"polygon", "path", "connector", "caption", "measure", "text-box":
		return p.draw(n, p.d.chain(n.a("draw:style-name")))
	}
	return nil // a thumbnail, a layer set, a form: nothing that prints
}

// frame draws a frame: a picture, a table or a text box at its place.
func (p *page) frame(n *nd) error {
	ch := p.d.chain(n.a("draw:style-name"))
	pl := p.place(n, ch)
	if !pl.ok() {
		return nil
	}
	if obj := n.find("object"); obj != nil && !p.d.shapesOnly {
		dir := safePath(strings.TrimPrefix(obj.a("xlink:href"), "./"))
		if xml := Chart(p.d.file, dir, &p.d.nodes); dir != "" && xml != nil {
			p.chart(pl, xml)
			return nil
		}
	}
	if data, part, ok := p.picture(n); ok {
		return p.pic(n, pl, ch, data, part)
	}
	if tbl := n.find("table"); tbl != nil {
		return p.table(tbl, pl)
	}
	tb := n.find("text-box")
	if tb == nil {
		return nil // an embedded object without a picture shows nothing
	}
	text, shown := p.textBlock(tb, n, ch)
	fill, filled := p.fill("graphic-properties", ch)
	line, lined := p.line(ch)
	if !filled && !lined && !shown {
		return nil
	}
	geom := p.geometry(n, pl)
	p.shape(n, pl, ch, geom, fill, line, text, shown)
	return nil
}

// chart writes the frame that shows a chart, and keeps its part.
func (p *page) chart(pl place, xml []byte) {
	p.d.deck.charts = append(p.d.deck.charts, xml)
	n := num(int64(len(p.d.deck.charts)))
	sid := num(int64(p.s.id()))
	rid := "rId" + num(int64(p.s.id()))
	p.s.rels.WriteString(`<Relationship Id="` + rid + `" Type="` + relOurs + `chart" Target="../charts/chart` + n + `.xml"/>`)
	p.s.covers(pl)
	p.s.body.WriteString(`<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="` + sid + `" name="Chart ` + sid +
		`"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm>` + pl.offset() + `</p:xfrm>` +
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart">` +
		`<c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="` + rid + `"/></a:graphicData></a:graphic></p:graphicFrame>`)
}

// What LibreOffice draws, and leaves out of its files, for a shape that does not
// say how its line and its inside look.
var (
	plainLook = &nd{kids: []*nd{{name: "graphic-properties", attr: map[string]string{"draw:stroke": "solid", "svg:stroke-color": "#3465a4"}}}}
	plainFill = &nd{kids: []*nd{{name: "graphic-properties", attr: map[string]string{"draw:fill": "solid", "draw:fill-color": "#729fcf"}}}}
)

// draw draws a shape that carries its own geometry.
func (p *page) draw(n *nd, ch chain) error {
	pl := p.place(n, ch)
	if !pl.ok() {
		return nil
	}
	ch = append(slices.Clone(ch), plainLook)
	switch d := strings.TrimSpace(n.a("svg:d")); {
	case n.name == "polygon", n.name == "path" && (strings.HasSuffix(d, "z") || strings.HasSuffix(d, "Z")):
		ch = append(ch, plainFill)
	case n.name != "line" && n.name != "polyline" && n.name != "connector" && n.name != "measure" && n.name != "path":
		ch = append(ch, plainFill)
	}
	box := n
	if tb := n.find("text-box"); tb != nil {
		box = tb
	}
	text, shown := p.textBlock(box, n, ch)
	fill, filled := p.fill("graphic-properties", ch)
	line, lined := p.line(ch)
	if !filled && !lined && !shown {
		return nil
	}
	geom := p.geometry(n, pl)
	p.shape(n, pl, ch, geom, fill, line, text, shown)
	return nil
}

// shape writes one p:sp with its place, its outline, its fill, its line and its
// words.
func (p *page) shape(n *nd, pl place, ch chain, geom, fill, line, text string, hasText bool) {
	if geom == "" {
		geom = rectGeom
	}
	p.shadow(pl, ch, geom)
	var b strings.Builder
	id := p.s.id()
	b.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="` + num(int64(id)) + `" name="Shape ` + num(int64(id)) +
		`"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm` + pl.turn() + `>` + pl.offset() + `</a:xfrm>`)
	b.WriteString(geom + fill + line + `</p:spPr>`)
	if hasText {
		b.WriteString(text)
	}
	b.WriteString(`</p:sp>`)
	p.s.covers(pl)
	p.s.body.WriteString(b.String())
}

// shadow draws the shade that a shape casts before the shape itself, since a
// reader of the result draws no shade of its own.
func (p *page) shadow(pl place, ch chain, geom string) {
	if ch.graphic("draw:shadow") != "visible" {
		return
	}
	dx := emu(ch.graphic("draw:shadow-offset-x"), 0)
	dy := emu(ch.graphic("draw:shadow-offset-y"), 0)
	if dx == 0 && dy == 0 {
		return
	}
	alpha := 1.0
	if v, ok := fraction(ch.graphic("draw:shadow-opacity")); ok {
		alpha = v
	}
	sh := place{x: clamp(float64(pl.x) + float64(dx)), y: clamp(float64(pl.y) + float64(dy)),
		w: pl.w, h: pl.h, flipH: pl.flipH, flipV: pl.flipV, rot: pl.rot}
	id := p.s.id()
	p.s.covers(sh)
	p.s.body.WriteString(`<p:sp><p:nvSpPr><p:cNvPr id="` + num(int64(id)) + `" name="Shade ` + num(int64(id)) +
		`"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm` + sh.turn() + `>` + sh.offset() + `</a:xfrm>` +
		geom + `<a:solidFill>` + colourXML(colourOr(ch.graphic("draw:shadow-color"), "808080"), alpha) +
		`</a:solidFill><a:ln><a:noFill/></a:ln></p:spPr></p:sp>`)
}

// rectGeom is the outline of a shape that does not say what it is.
const rectGeom = `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`

// picture gives the picture of a frame. A frame can hold more than one, such as
// the EMF of an embedded object and the picture that stands for it, and only a
// picture that a reader draws is taken.
func (p *page) picture(n *nd) ([]byte, string, bool) {
	for _, k := range n.all("image") {
		part := safePath(k.a("xlink:href"))
		if part == "" {
			continue
		}
		if data, ok := p.d.picture(part); ok {
			return data, part, true
		}
	}
	return nil, "", false
}

// safePath keeps a name of the file inside the package: nothing may become an
// address that a reader would fetch.
func safePath(href string) string {
	if href == "" || len(href) > 200 {
		return ""
	}
	if strings.Contains(href, "://") || strings.HasPrefix(href, "/") || strings.Contains(href, "..") {
		return ""
	}
	if strings.ContainsAny(href, ":?#\\") {
		return ""
	}
	return href
}

// pic writes one p:pic at its place.
func (p *page) pic(n *nd, pl place, ch chain, data []byte, part string) error {
	id := p.d.deck.rel(p.s, data, part)
	if id == "" {
		return nil
	}
	line, _ := p.line(ch)
	var b strings.Builder
	sid := p.s.id()
	b.WriteString(`<p:pic><p:nvPicPr><p:cNvPr id="` + num(int64(sid)) + `" name="Picture ` + num(int64(sid)) +
		`"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="` + id + `"/>` +
		crop(ch.graphic("fo:clip"), pl) + `<a:stretch><a:fillRect/></a:stretch></p:blipFill>` +
		`<p:spPr><a:xfrm` + pl.turn() + `>` + pl.offset() + `</a:xfrm>` + rectGeom + line + `</p:spPr></p:pic>`)
	p.s.covers(pl)
	p.s.body.WriteString(b.String())
	return nil
}

// crop turns the clipping of a picture into what DrawingML calls a source
// rectangle. The edges are lengths of the paper, so they are shares of the place
// that the picture would take without them.
func crop(clip string, pl place) string {
	const head = "rect("
	if !strings.HasPrefix(clip, head) || !strings.HasSuffix(clip, ")") {
		return ""
	}
	parts := strings.Split(clip[len(head):len(clip)-1], ",")
	if len(parts) != 4 {
		return ""
	}
	// The order of ODF is top, right, bottom and left.
	shares := [4]string{}
	for i, a := range parts {
		v, ok := length(a, 0)
		if !ok || v == 0 {
			continue
		}
		base := pl.h
		if i == 1 || i == 3 {
			base = pl.w
		}
		if base <= 0 {
			continue
		}
		shares[i] = num(clamp(v / float64(base) * 100000))
	}
	names := [4]string{"t", "r", "b", "l"}
	var b strings.Builder
	for i, v := range shares {
		if v != "" {
			b.WriteString(` ` + names[i] + `="` + v + `"`)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return `<a:srcRect` + b.String() + `/>`
}
