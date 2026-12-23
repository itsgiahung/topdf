package drawml

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// place gives the box of an element: its own a:xfrm, else the fallback.
func place(xfrm *ooxml.Node, def Box) Box {
	if def != (Box{}) {
		return def // the caller placed it, as a group does with its children
	}
	off, ext := xfrm.Kid("off"), xfrm.Kid("ext")
	if off == nil || ext == nil {
		return def
	}
	return Box{intOf(off, "x", def.X), intOf(off, "y", def.Y), intOf(ext, "cx", def.W), intOf(ext, "cy", def.H)}
}

// placeOf gives the box of an element: its own a:xfrm, else that of the
// placeholder it takes after, else the fallback of the caller.
func (c *Context) placeOf(xfrm *ooxml.Node, def Box) Box {
	if def == (Box{}) && xfrm == nil {
		for _, h := range c.Heirs {
			if hx := xfrmOf(h); hx != nil {
				xfrm = hx
				break
			}
		}
	}
	return place(xfrm, def)
}

// frame is the place of a group of shapes and the box its children count from.
type frame struct {
	x, y, w, h     int64
	cx, cy, cw, ch int64
	flipH, flipV   bool
	rot            int64
}

// frameOf reads the a:xfrm of a group. The place that the caller gives wins,
// so a drawing that comes from another part lands where the caller wants it.
func frameOf(x *ooxml.Node, box Box) frame {
	f := frame{
		x: intOf(x.Kid("off"), "x", 0), y: intOf(x.Kid("off"), "y", 0),
		w: intOf(x.Kid("ext"), "cx", 0), h: intOf(x.Kid("ext"), "cy", 0),
		cx: intOf(x.Kid("chOff"), "x", 0), cy: intOf(x.Kid("chOff"), "y", 0),
		cw: intOf(x.Kid("chExt"), "cx", 0), ch: intOf(x.Kid("chExt"), "cy", 0),
		flipH: x.Bool("flipH", false), flipV: x.Bool("flipV", false),
		rot: x.Int("rot", 0) % fullTurn,
	}
	if box != (Box{}) {
		f.x, f.y, f.w, f.h = box.X, box.Y, box.W, box.H
	}
	return f
}

// spin turns a box of the page around the middle of the group.
func (f frame) spin(b Box) Box {
	if f.rot == 0 {
		return b
	}
	sin, cos := math.Sincos(float64(f.rot) / fullTurn * 2 * math.Pi)
	mx, my := float64(f.x)+float64(f.w)/2, float64(f.y)+float64(f.h)/2
	dx, dy := float64(b.X)+float64(b.W)/2-mx, float64(b.Y)+float64(b.H)/2-my
	b.X = limit(int64(mx + dx*cos - dy*sin - float64(b.W)/2))
	b.Y = limit(int64(my + dx*sin + dy*cos - float64(b.H)/2))
	return b
}

// mapBox takes a box of the children's space to the space of the page. A shape
// that is turned on its side is stretched along the other axes.
func (f frame) mapBox(b Box, onSide bool) Box {
	if f.cw <= 0 || f.ch <= 0 {
		return b
	}
	if f.flipH {
		b.X = 2*f.cx + f.cw - b.X - b.W
	}
	if f.flipV {
		b.Y = 2*f.cy + f.ch - b.Y - b.H
	}
	out := Box{
		X: limit(f.x + (b.X-f.cx)*f.w/f.cw),
		Y: limit(f.y + (b.Y-f.cy)*f.h/f.ch),
		W: limit(b.W * f.w / f.cw),
		H: limit(b.H * f.h / f.ch),
	}
	if onSide {
		w, h := limit(b.W*f.h/f.ch), limit(b.H*f.w/f.cw)
		out = Box{limit(out.X + (out.W-w)/2), limit(out.Y + (out.H-h)/2), w, h}
	}
	return out
}

// group draws the shapes of a group, each where the group puts it.
func (c *Context) group(n *ooxml.Node, box Box, fill *ooxml.Node) error {
	pr := n.Kid("grpSpPr")
	f := frameOf(pr.Kid("xfrm"), box)
	if g := fillOf(pr); g != nil {
		fill = g
	}
	outer := c.turned
	defer func() { c.turned = outer }()
	c.turned = c.turned.with(pr.Kid("xfrm"))
	// The turns and mirrors of the groups around this one move its children too.
	f.rot, f.flipH, f.flipV = c.turned.rot, c.turned.flipH, c.turned.flipV
	for _, k := range n.Kids {
		switch k.Name {
		case "nvGrpSpPr", "grpSpPr", "xfrm":
			continue
		}
		child := f.spin(f.mapBox(place(xfrmOf(k), Box{}), OnSide(k)))
		if err := c.element(k, child, fill); err != nil {
			return err
		}
	}
	return nil
}

// OnSide tells whether an element is turned nearer to a quarter turn than to
// none or a half. Office then gives its box in a group or on a sheet as one
// sees it, with width and height changed round.
func OnSide(n *ooxml.Node) bool {
	quarter := (xfrmOf(n).Int("rot", 0)%fullTurn + fullTurn) % fullTurn / (fullTurn / 8)
	return quarter == 1 || quarter == 2 || quarter == 5 || quarter == 6
}

// xfrmOf gives the a:xfrm that holds the place of an element.
func xfrmOf(n *ooxml.Node) *ooxml.Node {
	switch n.Name {
	case "sp", "cxnSp", "pic":
		return n.Kid("spPr", "xfrm")
	case "grpSp":
		return n.Kid("grpSpPr", "xfrm")
	case "graphicFrame":
		return n.Kid("xfrm")
	}
	return nil
}

// sources gives the a:spPr-like places a shape takes what it does not say
// itself from: its own, then the placeholder of the layout, then of the master.
func (c *Context) sources(spPr *ooxml.Node) []*ooxml.Node {
	out := []*ooxml.Node{spPr}
	for _, h := range c.Heirs {
		if p := h.Kid("spPr"); p != nil {
			out = append(out, p)
		}
	}
	return out
}

// geometry copies the outline of a shape, or that of the placeholder it takes
// after. It gives "" when there is none, which is a rectangle.
func (c *Context) geometry(spPr *ooxml.Node) string {
	for _, src := range c.sources(spPr) {
		if g := src.Kid("prstGeom"); g != nil {
			return presetGeom(g)
		}
		if g := src.Kid("custGeom"); g != nil {
			return customGeom(g)
		}
	}
	return ""
}

func presetGeom(g *ooxml.Node) string {
	name := plainOr(g.Attr("prst"), "")
	if name == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<a:prstGeom prst="` + name + `"><a:avLst>`)
	for _, gd := range g.Kid("avLst").All("gd") {
		if n, f := gd.Attr("name"), gd.Attr("fmla"); plainOr(n, "") != "" && formulaOK(f) {
			b.WriteString(`<a:gd name="` + esc(n) + `" fmla="` + esc(f) + `"/>`)
		}
	}
	b.WriteString(`</a:avLst></a:prstGeom>`)
	return b.String()
}

// formulaOK keeps the arithmetic of a guide: operators, names and numbers.
func formulaOK(f string) bool {
	if f == "" || len(f) > 100 {
		return false
	}
	for _, r := range f {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == ' ', r == '+', r == '-', r == '*', r == '/', r == '?', r == ':', r == '.', r == ',':
		default:
			return false
		}
	}
	return true
}

var geomNames = map[string]bool{
	"avLst": true, "gdLst": true, "gd": true, "ahLst": true, "ahXY": true, "ahPts": true,
	"cxnLst": true, "cxn": true, "rect": true, "pathLst": true, "path": true,
	"moveTo": true, "lnTo": true, "arcTo": true, "cubicBezTo": true, "quadBezTo": true, "close": true, "pt": true,
}

var geomAttrs = map[string]bool{
	"x": true, "y": true, "w": true, "h": true, "name": true, "fmla": true, "ang": true,
	"l": true, "t": true, "r": true, "b": true, "fill": true, "stroke": true,
	"extrusionOk": true, "rect": true, "maxAdjY": true, "minAdjY": true, "adj": true,
	"wR": true, "hR": true, "stAng": true, "swAng": true,
}

// customGeom copies a custom outline, which is numbers and formulas only.
func customGeom(g *ooxml.Node) string {
	var b strings.Builder
	b.WriteString(`<a:custGeom>`)
	for _, k := range g.Kids {
		if geomNames[k.Name] {
			copyGeom(&b, k)
		}
	}
	b.WriteString(`</a:custGeom>`)
	return b.String()
}

func copyGeom(b *strings.Builder, n *ooxml.Node) {
	b.WriteString("<a:" + n.Name)
	for _, a := range n.Attrs {
		if !geomAttrs[a.Name.Local] {
			continue
		}
		v := a.Value
		if a.Name.Local == "fmla" {
			if !formulaOK(v) {
				continue
			}
		} else if !numberOK(v) && plainOr(v, "") == "" {
			continue
		}
		b.WriteString(` ` + a.Name.Local + `="` + esc(v) + `"`)
	}
	if len(n.Kids) == 0 {
		b.WriteString(`/>`)
		return
	}
	b.WriteString(`>`)
	for _, k := range n.Kids {
		if geomNames[k.Name] {
			copyGeom(b, k)
		}
	}
	b.WriteString(`</a:` + n.Name + `>`)
}

// body is what a text body says of its box: each property from the shape itself,
// else from the placeholder it takes after, else the usual one.
type body struct {
	ins   [4]int64 // left, top, right, bottom
	attrs [][2]string
}

func (c *Context) bodyOf(tx *ooxml.Node) body {
	from := []*ooxml.Node{tx.Kid("bodyPr")}
	for _, h := range c.Heirs {
		from = append(from, h.Kid("txBody", "bodyPr"))
	}
	attr := func(name string) string {
		for _, bp := range from {
			if v := bp.Attr(name); v != "" {
				return v
			}
		}
		return ""
	}
	var out body
	for i, a := range [4]string{"lIns", "tIns", "rIns", "bIns"} {
		out.ins[i] = inset(attr(a), i)
	}
	for _, name := range []string{"anchor", "anchorCtr", "wrap", "vert", "rot", "spcFirstLastPara", "compatLnSpc", "upright", "vertOverflow"} {
		v := attr(name)
		if name == "anchor" || name == "wrap" || name == "vert" || name == "vertOverflow" {
			v = plainOr(v, "")
		} else if !numberOK(v) {
			continue
		}
		if v != "" {
			out.attrs = append(out.attrs, [2]string{name, v})
		}
	}
	return out
}

// inset reads the margin of side i, or gives the usual one.
func inset(v string, i int) int64 {
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return limit(n)
	}
	return [4]int64{91440, 45720, 91440, 45720}[i]
}

func (b *body) drop(name string) {
	b.attrs = slices.DeleteFunc(b.attrs, func(a [2]string) bool { return a[0] == name })
}

func (b body) attr(name string) string {
	for _, a := range b.attrs {
		if a[0] == name {
			return a[1]
		}
	}
	return ""
}

func (b body) xml() string {
	var s strings.Builder
	s.WriteString(`<wps:bodyPr`)
	for i, a := range [4]string{"lIns", "tIns", "rIns", "bIns"} {
		s.WriteString(` ` + a + `="` + num(b.ins[i]) + `"`)
	}
	for _, a := range b.attrs {
		s.WriteString(` ` + a[0] + `="` + esc(a[1]) + `"`)
	}
	s.WriteString(`/>`)
	return s.String()
}

// The renderer cuts text off at the edge of its box, as Word does; on a slide it
// runs over. spill is by how much a box of text is larger than its shape, on every
// side, for the text to run over: the insets make up for it.
const spill = 4 << 20

// spillText writes text in a box of its own over the shape, without a cut.
func (c *Context) spillText(box Box, turn, text string, b body) {
	big := Box{box.X - spill, box.Y - spill, box.W + 2*spill, box.H + 2*spill}
	b.ins[0] += spill
	b.ins[2] += spill
	switch b.attr("anchor") {
	case "ctr": // the same room above and below
	case "b":
		b.ins[1], b.ins[3] = 0, b.ins[3]+spill
	default:
		b.ins[1], b.ins[3] = b.ins[1]+spill, 0
	}
	c.add(c.anchor(big, `<wps:wsp><wps:cNvSpPr/>`+spFrame(turn, big)+
		`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln><a:noFill/></a:ln></wps:spPr>`+
		`<wps:txbx><w:txbxContent>`+text+`</w:txbxContent></wps:txbx>`+b.xml()+`</wps:wsp>`), "")
}

// textRect gives how far the text of a shape stays from its sides: left, top,
// right, bottom. Text that PowerPoint lets run over must not be cut, and only a
// box of its own does that, so an outline that is not listed gives the whole
// shape. It is not ok for an outline whose text area is far from the middle,
// which is left to the renderer.
func (c *Context) textRect(spPr *ooxml.Node, box Box) (d [4]int64, ok bool) {
	const arc = 0.29289 // how far the middle of a quarter of a circle is from its corner
	w, h := float64(box.W), float64(box.H)
	sides := func(l, t, r, b float64) ([4]int64, bool) {
		return [4]int64{int64(w * l), int64(h * t), int64(w * r), int64(h * b)}, true
	}
	for _, src := range c.sources(spPr) {
		if g := src.Kid("custGeom"); g != nil {
			r := g.Kid("rect")
			return d, r == nil || r.Attr("l") == "l" && r.Attr("t") == "t" && r.Attr("r") == "r" && r.Attr("b") == "b"
		}
		g := src.Kid("prstGeom")
		if g == nil {
			continue
		}
		adj := func(name string, def int64) float64 {
			for _, gd := range g.Kid("avLst").All("gd") {
				if v, err := strconv.ParseInt(strings.TrimPrefix(gd.Attr("fmla"), "val "), 10, 64); err == nil && gd.Attr("name") == name {
					def = v
				}
			}
			return float64(clampN(def, 0, 100000)) / 100000
		}
		switch g.Attr("prst") {
		case "ellipse", "wedgeEllipseCallout":
			return sides(arc/2, arc/2, arc/2, arc/2)
		case "roundRect", "wedgeRoundRectCallout":
			name := "adj"
			if g.Attr("prst") != "roundRect" {
				name = "adj3"
			}
			v := int64(min(w, h) * min(adj(name, 16667), 0.5) * arc)
			return [4]int64{v, v, v, v}, true
		case "cloud", "cloudCallout":
			return sides(2977./21600, 3262./21600, 4513./21600, 4263./21600)
		case "triangle":
			a := adj("adj", 50000)
			return sides(a/2, 0.5, (1-a)/2, 0)
		case "diamond", "flowChartDecision":
			return sides(0.25, 0.25, 0.25, 0.25)
		case "rtTriangle":
			return sides(1./12, 7./12, 5./12, 1./12)
		case "rightArrow", "leftArrow", "leftRightArrow", "upArrow", "downArrow", "upDownArrow":
			body := adj("adj1", 50000)
			side, tip := (1-body)/2, adj("adj2", 50000)*min(w, h)*body
			switch across, along := tip/max(w, 1), tip/max(h, 1); g.Attr("prst") {
			case "rightArrow":
				return sides(0, side, across, side)
			case "leftArrow":
				return sides(across, side, 0, side)
			case "leftRightArrow":
				return sides(across, side, across, side)
			case "upArrow":
				return sides(side, along, side, 0)
			case "downArrow":
				return sides(side, 0, side, along)
			default:
				return sides(side, along, side, along)
			}
		case "parallelogram":
			v := (1 + 5*adj("adj", 25000)*min(w, h)/max(w, 1)) / 12
			return sides(v, v, v, v)
		case "trapezoid":
			v := min(1, adj("adj", 25000)*2*min(w, h)/max(w, 1)) / 3
			return sides(v, v, v, 0)
		case "flowChartInputOutput":
			return sides(0.2, 0, 0.2, 0)
		case "arc", "diagStripe", "corner", "halfFrame", "leftArrowCallout", "rightArrowCallout",
			"upArrowCallout", "downArrowCallout":
			return d, false
		}
		break
	}
	return d, true
}

// unlined tells whether no part of the outline takes a line. The renderer then
// draws a line on all of it.
func (c *Context) unlined(spPr *ooxml.Node) bool {
	for _, src := range c.sources(spPr) {
		if src.Kid("prstGeom") != nil {
			return false
		}
		if g := src.Kid("custGeom"); g != nil {
			paths := g.Kid("pathLst").All("path")
			for _, p := range paths {
				if p.Bool("stroke", true) {
					return false
				}
			}
			return len(paths) > 0
		}
	}
	return false
}

// numberOK keeps a signed number of the file.
func numberOK(v string) bool {
	if v == "" || len(v) > 12 {
		return false
	}
	for i, r := range v {
		switch {
		case r >= '0' && r <= '9':
		case r == '-' && i == 0:
		default:
			return false
		}
	}
	return true
}

// srcRect copies the crop of a picture, in thousandths of a percent. A mirrored
// picture is cropped on the other side.
func srcRect(n *ooxml.Node, flipH, flipV bool) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<a:srcRect`)
	for _, name := range []string{"l", "t", "r", "b"} {
		v := n.Attr(name)
		if v == "" || !numberOK(v) {
			continue
		}
		as := name
		if i := strings.Index("lr", name); flipH && i >= 0 {
			as = "rl"[i : i+1]
		}
		if i := strings.Index("tb", name); flipV && i >= 0 {
			as = "bt"[i : i+1]
		}
		b.WriteString(` ` + as + `="` + num(clampN(intOf(n, name, 0), -100000, 100000)) + `"`)
	}
	b.WriteString(`/>`)
	return b.String()
}

// image adds the picture that a blip names, with its colours changed and its
// mirrors as asked, and gives its r:embed.
func (c *Context) image(blip *ooxml.Node, flipH, flipV bool) string {
	rel, ok := c.Rels[blip.RID("embed")]
	if !ok || rel.Type == "" {
		return ""
	}
	a := c.adjustOf(blip)
	a.flipH, a.flipV = flipH, flipV
	key := rel.Target
	if a != (adjust{share: 1}) {
		key += fmt.Sprint(" ", a)
	}
	if id, ok := c.Doc.Known(key); ok {
		return id
	}
	data, err := c.File.Part(rel.Target)
	if err != nil || len(data) == 0 {
		return ""
	}
	if a != (adjust{share: 1}) {
		data = c.adjusted(data, a)
	}
	return c.Doc.Picture(key, data)
}
