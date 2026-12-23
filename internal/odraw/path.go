// Translated in part from ppt2pptx, see ../msppt/LICENSE-ppt2pptx.

package odraw

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/itsgiahung/topdf/internal/cfb"
)

// Complex reads the data an OfficeArt property table gives after its numbers.
func Complex(r Record) map[int][]byte {
	count := min(r.Instance, len(r.Body)/6)
	type item struct{ pid, size int }
	var ordered []item
	for i := range count {
		if opid := cfb.U16(r.Body, i*6); opid&0x8000 != 0 {
			ordered = append(ordered, item{opid & 0x3FFF, cfb.U32(r.Body, i*6+2)})
		}
	}
	at := count * 6
	out := map[int][]byte{}
	for _, it := range ordered {
		size := it.size
		// Some writers leave the six bytes of an array's header out of its size
		// in the table: the vertices, the segments, the sites and guides of a path.
		if slices.Contains([]int{325, 326, 337, 338, 341, 342, 343}, it.pid) && at <= len(r.Body)-6 {
			element := cfb.U16(r.Body, at+4)
			if element == 0 || element == 0xFFF0 {
				element = 4
			}
			if packed := cfb.U16(r.Body, at) * element; size == packed && at+size <= len(r.Body)-6 {
				size += 6
			}
		}
		out[it.pid] = cfb.Cut(r.Body, at, size)
		at += size
	}
	return out
}

// Step is one step of a freeform path.
type Step struct {
	Op  byte // 'M', 'L', 'C' or 'Z'
	Pts [3][2]int
}

// Path is a path a shape draws instead of a known shape.
type Path struct {
	Steps         []Step
	Width, Height int
}

// points reads the points of a freeform path.
func points(data []byte) [][2]int {
	if len(data) < 6 {
		return nil
	}
	count, element := cfb.U16(data, 0), cfb.U16(data, 4)
	switch element {
	case 0xFFF0, 0:
		element = 4
	case 0xFFF8:
		element = 8
	}
	var out [][2]int
	for at := 6; count > 0; count-- {
		if at+element > len(data) {
			break
		}
		if element >= 8 {
			out = append(out, [2]int{cfb.I32(data, at), cfb.I32(data, at+4)})
		} else {
			out = append(out, [2]int{cfb.I16(data, at), cfb.I16(data, at+2)})
		}
		at += element
	}
	return out
}

// segments reads the steps of a freeform path.
func segments(data []byte) []int {
	if len(data) < 6 {
		return nil
	}
	count, element := cfb.U16(data, 0), cfb.U16(data, 4)
	if element == 0 || element == 0xFFF0 {
		element = 2
	}
	limit := count
	if limit == 0 {
		limit = (len(data) - 6) / element
	}
	var out []int
	for at := 6; limit > 0; limit-- {
		if at+2 > len(data) {
			break
		}
		out = append(out, cfb.U16(data, at))
		at += element
	}
	return out
}

// Freeform turns the points and steps of a shape into a path.
func Freeform(properties map[int]int, complex map[int][]byte) *Path {
	ps := points(complex[325])
	// shortcut: a vertex that names a guide (0x80000000 and up) needs the guide
	// formulas; evaluate pGuides if such shapes show up from PowerPoint itself.
	guided := func(p [2]int) bool { return min(p[0], p[1]) < math.MinInt32+1024 }
	if len(ps) < 2 || slices.ContainsFunc(ps, guided) {
		return nil
	}
	var commands []Step
	at := 0
	for _, segment := range segments(complex[326]) {
		// Three bits say what to draw, the others how many times.
		times := max(segment&0x1FFF, 1)
		switch segment >> 13 {
		case 0:
			for ; times > 0 && at < len(ps); times-- {
				commands = append(commands, Step{Op: 'L', Pts: [3][2]int{ps[at]}})
				at++
			}
		case 1:
			for ; times > 0 && at+2 < len(ps); times-- {
				commands = append(commands, Step{Op: 'C', Pts: [3][2]int{ps[at], ps[at+1], ps[at+2]}})
				at += 3
			}
		case 2:
			if at < len(ps) {
				commands = append(commands, Step{Op: 'M', Pts: [3][2]int{ps[at]}})
				at++
			}
		case 3:
			commands = append(commands, Step{Op: 'Z'})
		}
	}
	return finishPath(commands, properties, ps)
}

// Arc is the curve of an arc: a quarter round, or the part between two points of
// the ellipse in the box that its first two points give.
func Arc(properties map[int]int, complex map[int][]byte) *Path {
	side := func(id, normal int) int {
		if v, ok := properties[id]; ok {
			return v
		}
		return normal
	}
	left, top, right, bottom := side(320, 0), side(321, 0), side(322, 21600), side(323, 21600)
	ps := points(complex[325])
	if len(ps) < 4 {
		ps = [][2]int{{-21600, 0}, {21600, 43200}, {0, 0}, {21600, 21600}}
	}
	middle := func(axis int) float64 { return (float64(ps[0][axis]) + float64(ps[1][axis])) / 2 }
	half := func(axis int) float64 { return math.Abs(float64(ps[1][axis])-float64(ps[0][axis])) / 2 }
	cx, cy, rx, ry := middle(0), middle(1), half(0), half(1)
	if rx < 1 || ry < 1 || right <= left || bottom <= top {
		return nil
	}
	angle := func(p [2]int) float64 { return math.Atan2((float64(p[1])-cy)/ry, (float64(p[0])-cx)/rx) }
	from := angle(ps[2])
	sweep := math.Mod(angle(ps[3])-from+4*math.Pi, 2*math.Pi)
	if sweep == 0 {
		sweep = 2 * math.Pi
	}
	at := func(a, k, turn float64) [2]int { // on the ellipse, and k along its tangent
		x, y := math.Cos(a)-turn*k*math.Sin(a), math.Sin(a)+turn*k*math.Cos(a)
		return [2]int{int(cx+rx*x) - left, int(cy+ry*y) - top}
	}
	const pieces = 4
	step := sweep / pieces
	k := 4.0 / 3 * math.Tan(step/4)
	path := &Path{Steps: []Step{{Op: 'M', Pts: [3][2]int{at(from, 0, 0)}}}, Width: right - left, Height: bottom - top}
	for i := range pieces {
		a := from + float64(i)*step
		path.Steps = append(path.Steps, Step{Op: 'C', Pts: [3][2]int{at(a, k, 1), at(a+step, k, -1), at(a+step, 0, 0)}})
	}
	return path
}

// finishPath keeps a path whole even when its steps are missing.
func finishPath(commands []Step, properties map[int]int, ps [][2]int) *Path {
	if len(commands) < 2 {
		commands = []Step{{Op: 'M', Pts: [3][2]int{ps[0]}}}
		for _, point := range ps[1:] {
			commands = append(commands, Step{Op: 'L', Pts: [3][2]int{point}})
		}
		if len(ps) >= 3 {
			commands = append(commands, Step{Op: 'Z'})
		}
	}
	width, height := max(properties[322], 1), max(properties[323], 1)
	for _, point := range ps {
		width, height = max(width, point[0]), max(height, point[1])
	}
	return &Path{commands, max(width, 1), max(height, 1)}
}

// HasPath tells whether a shape draws a path of its own.
func HasPath(shapeType int, complex map[int][]byte) bool {
	// An arc keeps points of its own for its adjustments; drawn as a path it
	// would lose most of itself.
	return shapeType == 0 || (shapeType != 19 && complex[325] != nil && complex[326] != nil)
}

// XML writes a path as DrawingML does.
func (p *Path) XML(filled bool) string {
	var commands strings.Builder
	for _, c := range p.Steps {
		switch c.Op {
		case 'M':
			fmt.Fprintf(&commands, `<a:moveTo><a:pt x="%d" y="%d"/></a:moveTo>`, c.Pts[0][0], c.Pts[0][1])
		case 'L':
			fmt.Fprintf(&commands, `<a:lnTo><a:pt x="%d" y="%d"/></a:lnTo>`, c.Pts[0][0], c.Pts[0][1])
		case 'C':
			fmt.Fprintf(&commands, `<a:cubicBezTo><a:pt x="%d" y="%d"/><a:pt x="%d" y="%d"/><a:pt x="%d" y="%d"/></a:cubicBezTo>`,
				c.Pts[0][0], c.Pts[0][1], c.Pts[1][0], c.Pts[1][1], c.Pts[2][0], c.Pts[2][1])
		case 'Z':
			commands.WriteString("<a:close/>")
		}
	}
	open := ""
	if !filled {
		open = ` fill="none"`
	}
	return `<a:custGeom><a:avLst/><a:gdLst/><a:ahLst/><a:cxnLst/><a:rect l="l" t="t" r="r" b="b"/>` +
		fmt.Sprintf(`<a:pathLst><a:path w="%d" h="%d"%s>`, p.Width, p.Height, open) +
		commands.String() + "</a:path></a:pathLst></a:custGeom>"
}
