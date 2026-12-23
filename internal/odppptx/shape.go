package odppptx

import (
	"math"
	"strings"
)

// place is where a shape goes on the paper, in EMU from its top left corner,
// with the turning and the mirrors that the file asks for. A shape that leans is
// drawn as an outline that already holds this; m is the way from the shape's own
// box to that outline.
type place struct {
	x, y, w, h int64
	flipH      bool
	flipV      bool
	rot        float64 // clockwise about the middle, in radians
	m          aff     // the shape's own box → the outline, when tilted
	ow, oh     int64   // the size of the shape's own box, where an outline is written
	tilted     bool    // the outline holds a skew or a mirror
}

func (pl place) ok() bool { return pl.w > 0 || pl.h > 0 }

// offset is the a:off and a:ext of a shape.
func (pl place) offset() string {
	return `<a:off x="` + num(pl.x) + `" y="` + num(pl.y) + `"/><a:ext cx="` +
		num(max(1, pl.w)) + `" cy="` + num(max(1, pl.h)) + `"/>`
}

// turn is what an a:xfrm says about turning the shape.
func (pl place) turn() string {
	s := ""
	if pl.rot != 0 {
		const full = 360 * 60000
		s = ` rot="` + num((int64(math.Round(pl.rot/(2*math.Pi)*full))+full)%full) + `"`
	}
	if pl.flipH {
		s += ` flipH="1"`
	}
	if pl.flipV {
		s += ` flipV="1"`
	}
	return s
}

// bounds is the upright box that holds the turned shape.
func (pl place) bounds() place {
	sin, cos := math.Sincos(pl.rot)
	w, h := float64(pl.w), float64(pl.h)
	bw, bh := math.Abs(w*cos)+math.Abs(h*sin), math.Abs(w*sin)+math.Abs(h*cos)
	return place{x: clamp(float64(pl.x) + (w-bw)/2), y: clamp(float64(pl.y) + (h-bh)/2), w: clamp(bw), h: clamp(bh)}
}

// aff is a way from the box of a shape to the paper: x' = a·x + c·y + e and
// y' = b·x + d·y + f.
type aff struct{ a, b, c, d, e, f float64 }

var noAff = aff{1, 0, 0, 1, 0, 0}

func (m aff) plain() bool { return m == noAff }

func (m aff) apply(x, y float64) (float64, float64) {
	return m.a*x + m.c*y + m.e, m.b*x + m.d*y + m.f
}

// also gives the way that does m, and then o.
func (m aff) also(o aff) aff {
	return aff{
		a: o.a*m.a + o.c*m.b, b: o.b*m.a + o.d*m.b,
		c: o.a*m.c + o.c*m.d, d: o.b*m.c + o.d*m.d,
		e: o.a*m.e + o.c*m.f + o.e, f: o.b*m.e + o.d*m.f + o.f,
	}
}

// move is the way that only shifts.
func move(x, y float64) aff { return aff{1, 0, 0, 1, x, y} }

// place gives where an element goes: its own size, or the one that its style
// gives, and then what draw:transform does to it.
func (p *page) place(n *nd, ch chain) place {
	pl := place{
		m: noAff,
		x: emu(n.a("svg:x"), emu(ch.graphic("svg:x"), 0)),
		y: emu(n.a("svg:y"), emu(ch.graphic("svg:y"), 0)),
		w: emu(n.a("svg:width"), emu(ch.graphic("svg:width"), 0)),
		h: emu(n.a("svg:height"), emu(ch.graphic("svg:height"), 0)),
	}
	pl.ow, pl.oh = pl.w, pl.h
	if x1, ok1 := length(n.a("svg:x1"), 0); ok1 {
		if y1, ok2 := length(n.a("svg:y1"), 0); ok2 {
			if x2, ok3 := length(n.a("svg:x2"), 0); ok3 {
				if y2, ok4 := length(n.a("svg:y2"), 0); ok4 {
					pl.x, pl.y = clamp(min(x1, x2)), clamp(min(y1, y2))
					pl.w, pl.h = clamp(math.Abs(x2-x1)), clamp(math.Abs(y2-y1))
					pl.flipH, pl.flipV = x2 < x1, y2 < y1
				}
			}
		}
	}
	m := p.transformOf(n, ch)
	if m.plain() {
		return pl
	}
	x0, y0 := float64(pl.x), float64(pl.y)
	if size := math.Hypot(m.a, m.b); size > 0 && math.Abs(m.a-m.d) < 1e-6*size && math.Abs(m.b+m.c) < 1e-6*size {
		w, h := float64(pl.w)*size, float64(pl.h)*size
		x, y := m.apply(x0+float64(pl.w)/2, y0+float64(pl.h)/2)
		pl.x, pl.y, pl.w, pl.h = clamp(x-w/2), clamp(y-h/2), clamp(w), clamp(h)
		pl.ow, pl.oh = pl.w, pl.h
		pl.rot = math.Atan2(m.b, m.a)
		return pl
	}
	loX, loY := math.Inf(1), math.Inf(1)
	hiX, hiY := math.Inf(-1), math.Inf(-1)
	for _, q := range [4][2]float64{{0, 0}, {float64(pl.w), 0}, {float64(pl.w), float64(pl.h)}, {0, float64(pl.h)}} {
		x, y := m.apply(x0+q[0], y0+q[1])
		loX, hiX = min(loX, x), max(hiX, x)
		loY, hiY = min(loY, y), max(hiY, y)
	}
	out := place{m: noAff, x: clamp(loX), y: clamp(loY),
		w: clamp(hiX - loX), h: clamp(hiY - loY), ow: pl.ow, oh: pl.oh}
	// A box that only moves and grows is still a box, and every outline is drawn
	// in such a box. Anything else has to be written out point by point.
	if m.b != 0 || m.c != 0 || m.a <= 0 || m.d <= 0 {
		out.tilted = true
		out.m = aff{m.a, m.b, m.c, m.d,
			m.a*x0 + m.c*y0 + m.e - loX,
			m.b*x0 + m.d*y0 + m.f - loY}
	}
	return out
}

// transformOf reads draw:transform. The functions of the list are done in the
// order in which a file writes them, each to what the one before it gave.
func (p *page) transformOf(n *nd, ch chain) aff {
	t := n.a("draw:transform")
	if t == "" {
		t = ch.graphic("draw:transform")
	}
	m := noAff
	for i := 0; i < len(t); {
		for i < len(t) && (t[i] == ' ' || t[i] == ',' || t[i] == '\n' || t[i] == '\t') {
			i++
		}
		start := i
		for i < len(t) && (t[i] >= 'a' && t[i] <= 'z' || t[i] >= 'A' && t[i] <= 'Z') {
			i++
		}
		name := t[start:i]
		for i < len(t) && (t[i] == ' ' || t[i] == ',') {
			i++
		}
		if i >= len(t) || t[i] != '(' {
			return m
		}
		end := strings.IndexByte(t[i:], ')')
		if end < 0 {
			return m
		}
		args := splitArgs(t[i+1 : i+end])
		i += end + 1
		switch name {
		case "rotate":
			if len(args) > 0 {
				if deg, ok := angleDeg(args[0]); ok {
					a := deg * math.Pi / 180
					// The paper counts its turning the other way round.
					m = m.also(aff{math.Cos(a), -math.Sin(a), math.Sin(a), math.Cos(a), 0, 0})
				}
			}
		case "translate":
			if len(args) > 0 {
				y := 0.0
				if len(args) > 1 {
					y = emuOf(args[1], 0)
				}
				m = m.also(move(emuOf(args[0], 0), y))
			}
		case "scale":
			if len(args) > 0 {
				sx := 1.0
				if v, _, ok := split(args[0]); ok {
					sx = v
				}
				sy := sx
				if len(args) > 1 {
					if v, _, ok := split(args[1]); ok {
						sy = v
					}
				}
				m = m.also(aff{sx, 0, 0, sy, 0, 0})
			}
		case "skewX":
			if len(args) > 0 {
				if deg, ok := angleDeg(args[0]); ok {
					// The paper leans against the angle the file gives, the
					// way LibreOffice draws it: skewX(45deg) moves the bottom
					// edge to the left, not to the right.
					m = m.also(aff{1, 0, -math.Tan(deg * math.Pi / 180), 1, 0, 0})
				}
			}
		case "skewY":
			if len(args) > 0 {
				if deg, ok := angleDeg(args[0]); ok {
					m = m.also(aff{1, math.Tan(deg * math.Pi / 180), 0, 1, 0, 0})
				}
			}
		}
	}
	return m
}

// splitArgs cuts the arguments of a transform function.
func splitArgs(s string) []string {
	out := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' })
	if len(out) > 8 {
		return out[:8]
	}
	return out
}

// angleDeg gives an angle of the file in degrees. A bare number is in radians.
func angleDeg(s string) (float64, bool) {
	v, unit, ok := split(s)
	if !ok {
		return 0, false
	}
	switch unit {
	case "deg":
		return v, true
	case "rad", "":
		return v * 180 / math.Pi, true
	case "grad":
		return v * 9 / 10, true
	}
	return 0, false
}

// geometry gives the outline of a shape. A leaning shape is drawn as an outline
// whose points already lean.
func (p *page) geometry(n *nd, pl place) string {
	switch n.name {
	case "rect":
		if r, ok := length(n.a("draw:corner-radius"), 0); ok && r > 0 {
			if pl.tilted {
				return rectPath(pl, r)
			}
			return roundGeom(r, pl)
		}
		if pl.tilted {
			return presetPath("rect", pl)
		}
		return rectGeom
	case "circle", "ellipse":
		kind := n.a("draw:kind")
		if pl.tilted && (kind == "" || kind == "full") {
			return ellipsePath(pl)
		}
		switch kind {
		case "", "full":
			return prstGeom("ellipse", "")
		case "arc":
			return prstGeom("arc", "")
		case "chord":
			return prstGeom("chord", "")
		case "section":
			return prstGeom("blockArc", "")
		}
		return prstGeom("pie", "")
	case "line", "measure":
		return prstGeom("line", "")
	case "connector":
		return connectorGeom(n.a("draw:type"))
	case "polyline", "polygon":
		if g := pointsGeom(n.a("draw:points"), n.a("svg:viewBox"), n.name == "polygon", pl); g != "" {
			return g
		}
		return rectGeom
	case "path":
		if g := svgGeom(n.a("svg:d"), n.a("svg:viewBox"), pl); g != "" {
			return g
		}
		return rectGeom
	}
	eg := n.find("enhanced-geometry")
	if eg == nil {
		if kind := n.a("draw:type"); kind != "" {
			if g := presetOf(kind); g != "" {
				return presetGeom(g, pl)
			}
		}
		return rectGeom
	}
	if g := presetOf(eg.a("draw:type")); g != "" {
		return presetGeom(g, pl)
	}
	if g := enhancedGeom(eg.a("draw:enhanced-path"), eg.a("svg:viewBox"), pl); g != "" {
		return g
	}
	return rectGeom
}

// presetGeom writes an outline that DrawingML knows, drawn out point by point
// when the shape is turned.
func presetGeom(name string, pl place) string {
	if pl.tilted {
		if g := presetPath(name, pl); g != "" {
			return g
		}
	}
	return prstGeom(name, "")
}

// presetOf turns the name that a file gives a shape into a DrawingML preset, or
// gives "" when it is not a shape that a reader knows.
func presetOf(kind string) string {
	if rest, ok := strings.CutPrefix(kind, "ooxml-"); ok {
		return rest
	}
	return shapePresets[kind]
}

var shapePresets = map[string]string{
	"rectangle": "rect", "round-rectangle": "roundRect", "ellipse": "ellipse",
	"circle": "ellipse", "line": "line", "lines": "line", "arc": "arc",
	"triangle": "triangle", "right-triangle": "rtTriangle", "diamond": "diamond",
	"trapezoid": "trapezoid", "parallelogram": "parallelogram", "pentagon": "pentagon",
	"hexagon": "hexagon", "octagon": "octagon", "cross": "plus", "plus": "plus",
	"star5": "star5", "star6": "star6", "star8": "star8", "cube": "cube",
	"can": "can", "ring": "donut", "donut": "donut", "paper": "flowChartDocument",
	"rectangular-paper": "flowChartProcess", "quadrat": "rect",
	"rounded-rectangle": "roundRect", "chevron": "chevron", "flow-chart-process": "flowChartProcess",
	"flow-chart-decision": "flowChartDecision", "cylinder": "can", "block-arc": "blockArc",
	"pie": "pie", "chord": "chord", "moon": "moon", "smiley": "smiley",
	"heart": "heart", "sun": "sun", "cloud": "cloud", "left-arrow": "leftArrow",
	"right-arrow": "rightArrow", "up-arrow": "upArrow", "down-arrow": "downArrow",
	"left-right-arrow": "leftRightArrow", "up-down-arrow": "upDownArrow",
	"quad-arrow": "quadArrow", "diagonal-square": "diamond",
}

// connectorGeom gives the outline of a connector by the kind of path that it
// takes from one end to the other.
func connectorGeom(kind string) string {
	switch kind {
	case "curve":
		return prstGeom("curvedConnector3", "")
	case "elbow":
		return prstGeom("bentConnector3", "")
	}
	return prstGeom("line", "")
}

// prstGeom writes an outline that DrawingML already knows.
func prstGeom(name, adj string) string {
	if name == "" {
		return ""
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return ""
		}
	}
	if len(name) > 30 {
		return ""
	}
	if adj == "" {
		return `<a:prstGeom prst="` + name + `"><a:avLst/></a:prstGeom>`
	}
	return `<a:prstGeom prst="` + name + `"><a:avLst><a:gd name="adj" fmla="val ` + adj + `"/></a:avLst></a:prstGeom>`
}

// roundGeom writes a rectangle with rounded corners of the radius given.
func roundGeom(radius float64, pl place) string {
	side := min(pl.w, pl.h)
	if side <= 0 {
		return rectGeom
	}
	adj := clamp(min(50000, radius/float64(side)*100000))
	return prstGeom("roundRect", num(adj))
}
