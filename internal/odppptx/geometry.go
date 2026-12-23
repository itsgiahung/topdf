package odppptx

import (
	"math"
	"strconv"
	"strings"
)

// maxPoints is what one outline may ask for: a real shape asks for a few dozen.
const maxPoints = 20000

// pathBuild writes an a:custGeom of the shape's own box, a thousandth of an EMU
// at a time, the way that place takes it to the paper.
type pathBuild struct {
	b      strings.Builder
	open   bool
	points int
	m      aff
}

// at takes one point of the outline to the paper.
func (pb *pathBuild) at(x, y float64) (string, string) {
	x, y = pb.m.apply(x, y)
	return pos(x), pos(y)
}

func (pb *pathBuild) full() bool { return pb.points >= maxPoints }

func (pb *pathBuild) move(x, y float64) {
	if pb.full() {
		return
	}
	pb.close()
	pb.points++
	pb.open = true
	px, py := pb.at(x, y)
	pb.b.WriteString(`<a:moveTo><a:pt x="` + px + `" y="` + py + `"/></a:moveTo>`)
}

func (pb *pathBuild) line(x, y float64) {
	if pb.full() || !pb.open {
		return
	}
	pb.points++
	px, py := pb.at(x, y)
	pb.b.WriteString(`<a:lnTo><a:pt x="` + px + `" y="` + py + `"/></a:lnTo>`)
}

func (pb *pathBuild) cubic(x1, y1, x2, y2, x, y float64) {
	if pb.full() || !pb.open {
		return
	}
	pb.points++
	x1s, y1s := pb.at(x1, y1)
	x2s, y2s := pb.at(x2, y2)
	xs, ys := pb.at(x, y)
	pb.b.WriteString(`<a:cubicBezTo><a:pt x="` + x1s + `" y="` + y1s +
		`"/><a:pt x="` + x2s + `" y="` + y2s + `"/><a:pt x="` + xs + `" y="` + ys + `"/></a:cubicBezTo>`)
}

func (pb *pathBuild) quad(x1, y1, x, y float64) {
	if pb.full() || !pb.open {
		return
	}
	pb.points++
	x1s, y1s := pb.at(x1, y1)
	xs, ys := pb.at(x, y)
	pb.b.WriteString(`<a:quadBezTo><a:pt x="` + x1s + `" y="` + y1s +
		`"/><a:pt x="` + xs + `" y="` + ys + `"/></a:quadBezTo>`)
}

func (pb *pathBuild) close() {
	if pb.open {
		pb.b.WriteString(`<a:close/>`)
		pb.open = false
	}
}

// xml gives the whole a:custGeom, in a box of the size given.
func (pb *pathBuild) xml(w, h float64) string {
	if pb.b.Len() == 0 {
		return ""
	}
	sizeW, sizeH := num(max(1, clamp(w))), num(max(1, clamp(h)))
	return `<a:custGeom><a:avLst/><a:gdLst/><a:ahLst/><a:cxnLst/>` +
		`<a:rect l="0" t="0" r="` + sizeW + `" b="` + sizeH + `"/><a:pathLst>` +
		`<a:path w="` + sizeW + `" h="` + sizeH + `">` + pb.b.String() +
		`</a:path></a:pathLst></a:custGeom>`
}

// pos rounds a coordinate of an outline to a whole number a reader takes.
func pos(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1<<24 {
		return "0"
	}
	return strconv.FormatInt(int64(math.Round(v)), 10)
}

// box reads a viewBox and gives its size.
func box(s string) (w, h float64, ok bool) {
	f := numbers(s, 4)
	if len(f) != 4 || f[2] <= 0 || f[3] <= 0 {
		return 0, 0, false
	}
	return f[2], f[3], true
}

// numbers gives the first n numbers of a string of the file.
func numbers(s string, n int) []float64 {
	var out []float64
	r := &numberReader{s: s}
	for len(out) < n {
		v, ok := r.number()
		if !ok {
			return out
		}
		out = append(out, v)
	}
	return out
}

// pointsGeom writes a polygon or a polyline from the points that the file gives.
// The points are shares of the view box, which fills the box of the shape.
func pointsGeom(points, viewBox string, closed bool, pl place) string {
	f := numbers(points, 2*maxPoints)
	if len(f) < 4 || len(f)%2 != 0 {
		return ""
	}
	w, h, ok := box(viewBox)
	loX, loY := 0.0, 0.0
	if !ok {
		w, h = spread(f)
		loX, loY = f[0], f[1]
	}
	if w <= 0 || h <= 0 {
		return ""
	}
	sx, sy := float64(pl.ow)/w, float64(pl.oh)/h
	pb := &pathBuild{m: pl.m}
	for i := 0; i+1 < len(f); i += 2 {
		if i == 0 {
			pb.move((f[i]-loX)*sx, (f[i+1]-loY)*sy)
		} else {
			pb.line((f[i]-loX)*sx, (f[i+1]-loY)*sy)
		}
	}
	if closed {
		pb.close()
	}
	return pb.xml(float64(pl.w), float64(pl.h))
}

// spread gives the size of the box that a list of pairs fills.
func spread(f []float64) (w, h float64) {
	loX, loY := math.Inf(1), math.Inf(1)
	hiX, hiY := math.Inf(-1), math.Inf(-1)
	for i := 0; i+1 < len(f); i += 2 {
		loX, hiX = min(loX, f[i]), max(hiX, f[i])
		loY, hiY = min(loY, f[i+1]), max(hiY, f[i+1])
	}
	if math.IsInf(loX, 1) || math.IsInf(loY, 1) {
		return 0, 0
	}
	return hiX - loX, hiY - loY
}

// enhancedGeom writes the outline of a shape of the file that describes its own
// path. Only a path of plain numbers is taken: one that works out its points
// from the place of the shape is left as a rectangle.
func enhancedGeom(path, viewBox string, pl place) string {
	if path == "" {
		return ""
	}
	w, h, ok := box(viewBox)
	if !ok {
		return ""
	}
	r := &numberReader{s: path}
	sx, sy := float64(pl.ow)/w, float64(pl.oh)/h
	var cmd byte
	pb := &pathBuild{m: pl.m}
	for pb.points < maxPoints {
		r.skip()
		if r.s == "" {
			break
		}
		if c := r.s[0]; c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			cmd = c
			r.s = r.s[1:]
			continue
		}
		if r.s[0] == '?' {
			return "" // the points are worked out from the place of the shape
		}
		switch cmd {
		case 'M', 'L':
			x, ok1 := r.number()
			y, ok2 := r.number()
			if !ok1 || !ok2 {
				return pb.xml(float64(pl.w), float64(pl.h))
			}
			if cmd == 'M' {
				pb.move(x*sx, y*sy)
				cmd = 'L'
			} else {
				pb.line(x*sx, y*sy)
			}
		case 'C':
			x1, ok1 := r.number()
			y1, ok2 := r.number()
			x2, ok3 := r.number()
			y2, ok4 := r.number()
			x, ok5 := r.number()
			y, ok6 := r.number()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				return pb.xml(float64(pl.w), float64(pl.h))
			}
			pb.cubic(x1*sx, y1*sy, x2*sx, y2*sy, x*sx, y*sy)
		case 'Q':
			x1, ok1 := r.number()
			y1, ok2 := r.number()
			x, ok3 := r.number()
			y, ok4 := r.number()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return pb.xml(float64(pl.w), float64(pl.h))
			}
			pb.quad(x1*sx, y1*sy, x*sx, y*sy)
		case 'Z':
			pb.close()
			cmd = 0
		default:
			return "" // an arc, or something else that is not simple
		}
	}
	return pb.xml(float64(pl.w), float64(pl.h))
}

// numberReader reads the numbers of a path of the file, one after another.
type numberReader struct {
	s string
}

func (r *numberReader) skip() {
	r.s = strings.TrimLeft(r.s, " \t\r\n,")
}

func (r *numberReader) number() (float64, bool) {
	r.skip()
	s := r.s
	i, digits := 0, 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if k := j; k < len(s) && s[k] >= '0' && s[k] <= '9' {
			for k < len(s) && s[k] >= '0' && s[k] <= '9' {
				k++
			}
			i = k
		}
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	r.s = s[i:]
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// svgOp is one step of an outline: a move, a line, a curve of three points, or
// the end of a subpath. The points are absolute.
type svgOp struct {
	op byte
	v  [6]float64
}

// svgGeom writes an outline given in the syntax of SVG, which is what a
// draw:path of the file holds.
func svgGeom(d, viewBox string, pl place) string {
	if d == "" {
		return ""
	}
	r := &svgReader{s: d}
	var ops []svgOp
	for len(ops) < maxPoints {
		op, ok := r.next()
		if !ok {
			break
		}
		ops = append(ops, op)
	}
	if len(ops) == 0 {
		return ""
	}
	loX, loY := math.Inf(1), math.Inf(1)
	hiX, hiY := math.Inf(-1), math.Inf(-1)
	take := func(x, y float64) {
		loX, hiX = min(loX, x), max(hiX, x)
		loY, hiY = min(loY, y), max(hiY, y)
	}
	for _, op := range ops {
		switch op.op {
		case 'M', 'L':
			take(op.v[0], op.v[1])
		case 'C':
			for i := 0; i+1 < 6; i += 2 {
				take(op.v[i], op.v[i+1])
			}
		}
	}
	if math.IsInf(loX, 1) {
		return ""
	}
	w, h := hiX-loX, hiY-loY
	if w <= 0 || h <= 0 {
		if vw, vh, ok := box(viewBox); ok {
			w, h = vw, vh
		}
	}
	if w <= 0 || h <= 0 {
		w, h = 1, 1
	}
	// The path fills the box of the shape.
	sx, sy := float64(pl.ow)/w, float64(pl.oh)/h
	pb := &pathBuild{m: pl.m}
	for _, op := range ops {
		switch op.op {
		case 'M':
			pb.move((op.v[0]-loX)*sx, (op.v[1]-loY)*sy)
		case 'L':
			pb.line((op.v[0]-loX)*sx, (op.v[1]-loY)*sy)
		case 'C':
			pb.cubic((op.v[0]-loX)*sx, (op.v[1]-loY)*sy, (op.v[2]-loX)*sx, (op.v[3]-loY)*sy,
				(op.v[4]-loX)*sx, (op.v[5]-loY)*sy)
		case 'Z':
			pb.close()
		}
	}
	return pb.xml(float64(pl.w), float64(pl.h))
}

// svgReader walks the syntax of SVG paths, keeping the place of the pen so that
// the relative steps of the file can be made absolute.
type svgReader struct {
	s      string
	x, y   float64 // where the pen is
	sx, sy float64 // where the subpath started
	cx, cy float64 // the last control point, for the smooth curves
	last   byte
}

func (r *svgReader) next() (svgOp, bool) {
	r.s = strings.TrimLeft(r.s, " \t\r\n,")
	if r.s == "" {
		return svgOp{}, false
	}
	if c := r.s[0]; c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
		r.s = r.s[1:]
		r.last = c
		switch c | 0x20 {
		case 'z':
			r.x, r.y = r.sx, r.sy
			return svgOp{op: 'Z'}, true
		}
	}
	cmd := r.last | 0x20
	rel := r.last >= 'a' && r.last <= 'z'
	switch cmd {
	case 'm', 'l', 't':
		x, ok1 := r.number()
		y, ok2 := r.number()
		if !ok1 || !ok2 {
			return svgOp{}, false
		}
		if rel {
			x, y = r.x+x, r.y+y
		}
		if cmd == 'm' {
			r.x, r.y, r.sx, r.sy = x, y, x, y
			if r.last == 'm' {
				r.last = 'l'
			} else {
				r.last = 'L'
			}
			return svgOp{op: 'M', v: [6]float64{x, y}}, true
		}
		if cmd == 't' {
			cx, cy := 2*r.x-r.cx, 2*r.y-r.cy
			op := curveToQuad(r, cx, cy, x, y)
			r.cx, r.cy = cx, cy
			return op, true
		}
		r.x, r.y = x, y
		return svgOp{op: 'L', v: [6]float64{x, y}}, true
	case 'h', 'v':
		v, ok := r.number()
		if !ok {
			return svgOp{}, false
		}
		x, y := r.x, r.y
		if cmd == 'h' {
			x = v
			if rel {
				x = r.x + v
			}
		} else {
			y = v
			if rel {
				y = r.y + v
			}
		}
		r.x, r.y = x, y
		return svgOp{op: 'L', v: [6]float64{x, y}}, true
	case 'c':
		x1, ok1 := r.number()
		y1, ok2 := r.number()
		x2, ok3 := r.number()
		y2, ok4 := r.number()
		x, ok5 := r.number()
		y, ok6 := r.number()
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
			return svgOp{}, false
		}
		if rel {
			x1, y1, x2, y2, x, y = r.x+x1, r.y+y1, r.x+x2, r.y+y2, r.x+x, r.y+y
		}
		r.cx, r.cy = x2, y2
		r.x, r.y = x, y
		return svgOp{op: 'C', v: [6]float64{x1, y1, x2, y2, x, y}}, true
	case 's':
		x2, ok1 := r.number()
		y2, ok2 := r.number()
		x, ok3 := r.number()
		y, ok4 := r.number()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return svgOp{}, false
		}
		x1, y1 := r.x, r.y
		if p := r.last | 0x20; p == 's' || p == 'c' {
			x1, y1 = 2*r.x-r.cx, 2*r.y-r.cy
		}
		if rel {
			x2, y2, x, y = r.x+x2, r.y+y2, r.x+x, r.y+y
		}
		r.cx, r.cy = x2, y2
		r.x, r.y = x, y
		return svgOp{op: 'C', v: [6]float64{x1, y1, x2, y2, x, y}}, true
	case 'q':
		cx, ok1 := r.number()
		cy, ok2 := r.number()
		x, ok3 := r.number()
		y, ok4 := r.number()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return svgOp{}, false
		}
		if rel {
			cx, cy, x, y = r.x+cx, r.y+cy, r.x+x, r.y+y
		}
		sx, sy := r.x, r.y
		r.cx, r.cy = cx, cy
		r.x, r.y = x, y
		return svgOp{op: 'C', v: quadToCubic(cx, cy, x, y, sx, sy)}, true
	case 'a':
		// An arc is taken as the line to its end, which keeps the shape whole.
		for i := 0; i < 5; i++ {
			if _, ok := r.number(); !ok {
				return svgOp{}, false
			}
		}
		x, ok1 := r.number()
		y, ok2 := r.number()
		if !ok1 || !ok2 {
			return svgOp{}, false
		}
		if rel {
			x, y = r.x+x, r.y+y
		}
		r.x, r.y = x, y
		return svgOp{op: 'L', v: [6]float64{x, y}}, true
	}
	return svgOp{}, false
}

// curveToQuad turns the smooth quadratic step of the file into a cubic one.
func curveToQuad(r *svgReader, cx, cy, x, y float64) svgOp {
	sx, sy := r.x, r.y
	r.x, r.y = x, y
	return svgOp{op: 'C', v: quadToCubic(cx, cy, x, y, sx, sy)}
}

func (r *svgReader) number() (float64, bool) {
	n := &numberReader{s: r.s}
	v, ok := n.number()
	r.s = n.s
	return v, ok
}

// quadToCubic turns a quadratic curve into the cubic one that a reader wants.
func quadToCubic(cx, cy, x, y, fromX, fromY float64) [6]float64 {
	return [6]float64{
		fromX + 2.0/3.0*(cx-fromX), fromY + 2.0/3.0*(cy-fromY),
		x + 2.0/3.0*(cx-x), y + 2.0/3.0*(cy-y),
		x, y,
	}
}

// presetPath draws the few outlines that files turn most, out of shares of the
// box of the shape.
func presetPath(name string, pl place) string {
	var pts [][2]float64 // shares of the box
	switch name {
	case "rect":
		pts = [][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	case "hexagon":
		pts = [][2]float64{{0.25, 0}, {0.75, 0}, {1, 0.5}, {0.75, 1}, {0.25, 1}, {0, 0.5}}
	case "triangle":
		pts = [][2]float64{{0.5, 0}, {1, 1}, {0, 1}}
	case "rtTriangle":
		pts = [][2]float64{{0, 0}, {0, 1}, {1, 1}}
	case "diamond":
		pts = [][2]float64{{0.5, 0}, {1, 0.5}, {0.5, 1}, {0, 0.5}}
	case "pentagon":
		pts = [][2]float64{{0.5, 0}, {1, 0.38}, {0.81, 1}, {0.19, 1}, {0, 0.38}}
	case "octagon":
		pts = [][2]float64{{0.29, 0}, {0.71, 0}, {1, 0.29}, {1, 0.71}, {0.71, 1}, {0.29, 1}, {0, 0.71}, {0, 0.29}}
	case "ellipse":
		return ellipsePath(pl)
	}
	if len(pts) < 3 {
		return ""
	}
	w, h := float64(pl.ow), float64(pl.oh)
	pb := &pathBuild{m: pl.m}
	for i, q := range pts {
		if i == 0 {
			pb.move(q[0]*w, q[1]*h)
		} else {
			pb.line(q[0]*w, q[1]*h)
		}
	}
	pb.close()
	return pb.xml(float64(pl.w), float64(pl.h))
}

// ellipsePath draws the ellipse that fills the box, out of four curves.
func ellipsePath(pl place) string {
	w, h := float64(pl.ow), float64(pl.oh)
	const k = 0.5522847498
	cx, cy := w/2, h/2
	kx, ky := cx*k, cy*k
	pb := &pathBuild{m: pl.m}
	pb.move(cx, 0)
	pb.cubic(cx+kx, 0, w, cy-ky, w, cy)
	pb.cubic(w, cy+ky, cx+kx, h, cx, h)
	pb.cubic(cx-kx, h, 0, cy+ky, 0, cy)
	pb.cubic(0, cy-ky, cx-kx, 0, cx, 0)
	pb.close()
	return pb.xml(float64(pl.w), float64(pl.h))
}

// rectPath draws a box with rounded corners of the radius given.
func rectPath(pl place, r float64) string {
	w, h := float64(pl.ow), float64(pl.oh)
	r = min(r, min(w, h)/2)
	if r <= 0 {
		return presetPath("rect", pl)
	}
	const k = 0.5522847498
	kr := r * k
	pb := &pathBuild{m: pl.m}
	pb.move(r, 0)
	pb.line(w-r, 0)
	pb.cubic(w-r+kr, 0, w, r-kr, w, r)
	pb.line(w, h-r)
	pb.cubic(w, h-r+kr, w-r+kr, h, w-r, h)
	pb.line(r, h)
	pb.cubic(r-kr, h, 0, h-r+kr, 0, h-r)
	pb.line(0, r)
	pb.cubic(0, r-kr, r-kr, 0, r, 0)
	pb.close()
	return pb.xml(float64(pl.w), float64(pl.h))
}
