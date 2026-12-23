package odppptx

import (
	"strings"
)

// fill gives the fill of one kind of properties and says whether it paints.
func (p *page) fill(set string, c chain) (string, bool) {
	got := c.get(set, "draw:fill")
	alpha := 1.0
	if v, ok := fraction(c.get(set, "draw:opacity")); ok {
		alpha = v
	}
	switch got {
	case "solid":
		if rgb, ok := fillColour(c.get(set, "draw:fill-color")); ok {
			if g, ok := p.alphaFill(c.get(set, "draw:opacity-name"), rgb, alpha); ok {
				return g, true
			}
			return `<a:solidFill>` + colourXML(rgb, alpha) + `</a:solidFill>`, true
		}
	case "gradient":
		return p.gradient(c.get(set, "draw:fill-gradient-name"), alpha)
	case "bitmap":
		return p.bitmapFill(c.get(set, "draw:fill-image-name"), c.get(set, "style:repeat"))
	case "hatch":
		if rgb, ok := p.hatchColour(c, set); ok {
			return `<a:solidFill>` + colourXML(rgb, alpha) + `</a:solidFill>`, true
		}
	}
	return `<a:noFill/>`, false
}

// hatchColour gives the colour that a hatch looks like from afar: its lines
// over the colour behind them.
func (p *page) hatchColour(c chain, set string) (string, bool) {
	h := p.d.hatch[c.get(set, "draw:fill-hatch-name")]
	if h == nil {
		return "", false
	}
	line, ok := fillColour(h.a("draw:color"))
	if !ok {
		return "", false
	}
	back, hasBack := fillColour(c.get(set, "draw:fill-color"))
	if c.get(set, "draw:fill-hatch-solid") == "true" && hasBack {
		return blend(line, back, 0.25), true
	}
	return blend(line, "FFFFFF", 0.5), true
}

// fillColour gives the colour of a fill. A fill of the colour of the window is
// the black of the paper, not the white of the screen.
func fillColour(v string) (string, bool) {
	rgb := colourOr(v, "")
	return rgb, rgb != ""
}

// alphaFill draws the transparency gradient that covers a solid fill: the same
// colour at both ends, with the opacity that the draw:opacity of the file
// gives at each of them.
func (p *page) alphaFill(name, rgb string, alpha float64) (string, bool) {
	o := p.d.opac[name]
	if o == nil {
		return "", false
	}
	from, to := 1.0, 1.0
	if v, ok := fraction(o.a("draw:start")); ok {
		from = v
	}
	if v, ok := fraction(o.a("draw:end")); ok {
		to = v
	}
	var b strings.Builder
	b.WriteString(`<a:gradFill rotWithShape="0"><a:gsLst>`)
	style := o.a("draw:style")
	if style == "radial" || style == "ellipsoid" || style == "square" || style == "rectangular" {
		// Such a gradient starts at the border and ends at its centre, the way
		// LibreOffice draws a transparency: the centre takes draw:end.
		b.WriteString(`<a:gs pos="0">` + colourXML(rgb, to*alpha) + `</a:gs>`)
		b.WriteString(`<a:gs pos="100000">` + colourXML(rgb, from*alpha) + `</a:gs></a:gsLst>`)
		if style == "radial" || style == "ellipsoid" {
			b.WriteString(`<a:path path="circle">` + focusOf(o) + `</a:path>`)
		} else {
			b.WriteString(`<a:path path="rect">` + focusOf(o) + `</a:path>`)
		}
	} else {
		b.WriteString(`<a:gs pos="0">` + colourXML(rgb, from*alpha) + `</a:gs>`)
		b.WriteString(`<a:gs pos="100000">` + colourXML(rgb, to*alpha) + `</a:gs></a:gsLst>`)
		b.WriteString(`<a:lin ang="` + num(gradientAngle(o.a("draw:angle"))) + `" scaled="1"/>`)
	}
	b.WriteString(`</a:gradFill>`)
	return b.String(), true
}

// focusOf gives the fillToRect that names the centre of a gradient of the file,
// which is where such a gradient starts.
func focusOf(o *nd) string {
	cx, cy := 0.5, 0.5
	if v, ok := fraction(o.a("draw:cx")); ok {
		cx = v
	}
	if v, ok := fraction(o.a("draw:cy")); ok {
		cy = v
	}
	return `<a:fillToRect l="` + num(int64(cx*100000)) + `" t="` + num(int64(cy*100000)) +
		`" r="` + num(int64((1-cx)*100000)) + `" b="` + num(int64((1-cy)*100000)) + `"/>`
}

// gradient draws one of the gradients that the styles of the file describe.
func (p *page) gradient(name string, alpha float64) (string, bool) {
	g := p.d.grad[name]
	if g == nil {
		return `<a:noFill/>`, false
	}
	var stops []string
	for _, st := range g.all("gradient-stop") {
		if st.a("loext:color-type") != "rgb" {
			continue
		}
		rgb, ok := colour(st.a("loext:color-value"))
		if !ok {
			continue
		}
		offset := 0.0
		if f := numbers(st.a("svg:offset"), 1); len(f) == 1 {
			offset = clampF(f[0])
		}
		stops = append(stops, `<a:gs pos="`+num(int64(offset*100000))+`">`+colourXML(rgb, 1)+`</a:gs>`)
	}
	if len(stops) < 2 {
		stops = nil
		start, ok1 := colour(g.a("draw:start-color"))
		end, ok2 := colour(g.a("draw:end-color"))
		if !ok1 || !ok2 {
			if ok1 {
				return `<a:solidFill>` + colourXML(start, alpha) + `</a:solidFill>`, true
			}
			return `<a:noFill/>`, false
		}
		from, to := 1.0, 1.0
		if v, ok := fraction(g.a("draw:start-intensity")); ok {
			from = v
		}
		if v, ok := fraction(g.a("draw:end-intensity")); ok {
			to = v
		}
		stops = append(stops, `<a:gs pos="0">`+colourXML(start, from*alpha)+`</a:gs>`,
			`<a:gs pos="100000">`+colourXML(end, to*alpha)+`</a:gs>`)
	}
	var b strings.Builder
	b.WriteString(`<a:gradFill rotWithShape="0"><a:gsLst>`)
	for _, s := range stops {
		b.WriteString(s)
	}
	b.WriteString(`</a:gsLst>`)
	switch g.a("draw:style") {
	case "radial", "ellipsoid":
		b.WriteString(`<a:path path="circle"><a:fillToRect l="50000" t="50000" r="50000" b="50000"/></a:path>`)
	case "rectangular", "square":
		b.WriteString(`<a:path path="rect"><a:fillToRect l="50000" t="50000" r="50000" b="50000"/></a:path>`)
	default:
		b.WriteString(`<a:lin ang="` + num(gradientAngle(g.a("draw:angle"))) + `" scaled="1"/>`)
	}
	b.WriteString(`</a:gradFill>`)
	return b.String(), true
}

// gradientAngle turns the angle of a gradient of the file, which it counts in
// tenths of a degree against the clock from the top of the paper, into the one
// that DrawingML wants: the turning of the axis along which the gradient runs,
// clockwise from the paper's edge. A gradient of zero runs down the paper.
func gradientAngle(v string) int64 {
	if v == "" {
		return 0
	}
	deg := 0.0
	if strings.HasSuffix(v, "deg") {
		f, ok := angleDeg(v)
		if !ok {
			return 0
		}
		deg = f
	} else {
		n, ok := number(v)
		if !ok {
			return 0
		}
		deg = float64(n) / 10 // the file counts tenths of a degree
	}
	return clamp((90 - deg) * 60000)
}

// bitmapFill draws a picture as the fill of a shape.
func (p *page) bitmapFill(name, repeat string) (string, bool) {
	img := p.d.images[name]
	if img == nil {
		return `<a:noFill/>`, false
	}
	part := safePath(img.a("xlink:href"))
	if part == "" {
		return `<a:noFill/>`, false
	}
	data, ok := p.d.picture(part)
	if !ok {
		return `<a:noFill/>`, false
	}
	id := p.d.deck.rel(p.s, data, part)
	if id == "" {
		return `<a:noFill/>`, false
	}
	if repeat == "repeat" {
		return `<a:blipFill><a:blip r:embed="` + id + `"/><a:tile tx="0" ty="0" sx="100000" sy="100000"/></a:blipFill>`, true
	}
	return `<a:blipFill><a:blip r:embed="` + id + `"/><a:stretch><a:fillRect/></a:stretch></a:blipFill>`, true
}

// line gives the outline of a shape and says whether it is drawn.
func (p *page) line(c chain) (string, bool) {
	stroke := c.graphic("draw:stroke")
	if stroke != "solid" && stroke != "dash" {
		return `<a:ln><a:noFill/></a:ln>`, false
	}
	rgb, ok := colour(c.graphic("svg:stroke-color"))
	if !ok {
		rgb = "000000"
	}
	// A line of no width is the thinnest line a reader draws, not a missing one.
	width := clampN(emu(c.graphic("svg:stroke-width"), 9525), 6350, 1<<24)
	var b strings.Builder
	b.WriteString(`<a:ln w="` + num(width) + `" cap="flat">`)
	b.WriteString(`<a:solidFill>` + colourXML(rgb, 1) + `</a:solidFill>`)
	if stroke == "dash" {
		if kind := p.d.dashKind(c.graphic("draw:stroke-dash")); kind != "solid" {
			b.WriteString(`<a:prstDash val="` + kind + `"/>`)
		}
	}
	for _, end := range [][2]string{{"headEnd", "draw:marker-start"}, {"tailEnd", "draw:marker-end"}} {
		if c.graphic(end[1]) != "" {
			b.WriteString(`<a:` + end[0] + ` type="triangle" w="med" len="med"/>`)
		}
	}
	b.WriteString(`</a:ln>`)
	return b.String(), true
}

// dashKind turns the dashes of the file into the pattern closest to them.
func (d *doc) dashKind(name string) string {
	g := d.dash[name]
	if g == nil {
		return "dash"
	}
	if g.Int("draw:dots1", 0) == 0 {
		return "solid"
	}
	mark := emuOf(g.a("draw:dots1-length"), 0)
	gap := emuOf(g.a("draw:distance"), 0)
	switch {
	case mark <= 0 || gap <= 0:
		return "dash"
	case mark*3 <= gap:
		return "sysDot"
	case mark <= gap:
		return "dot"
	}
	return "dash"
}

// background writes the fill of the paper, from the page, or from its master
// when the page says nothing about it.
func (p *page) background(b *strings.Builder) error {
	if p.disp.get("drawing-page-properties", "presentation:background-visible") == "false" {
		return nil
	}
	for _, c := range []chain{p.d.chain(p.page.a("draw:style-name")), p.d.chain(p.master.a("draw:style-name"))} {
		if !c.present("drawing-page-properties", "draw:fill") {
			continue
		}
		fill, ok := p.fill("drawing-page-properties", c)
		if !ok {
			return nil
		}
		b.WriteString(`<p:bg><p:bgPr>` + fill + `<a:effectLst/></p:bgPr></p:bg>`)
		return nil
	}
	return nil
}
