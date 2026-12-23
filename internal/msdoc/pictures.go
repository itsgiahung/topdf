package msdoc

import (
	"encoding/binary"
	"fmt"

	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/odraw"
)

var le = binary.LittleEndian

// inline reads a picture that stands in the text like a letter. Its size is in
// twentieths of a point.
func (d *doc) inline(at int) (data []byte, kind string, width, height int, cut crop) {
	pic := cfb.Cut(d.data, at, cfb.U32(d.data, at))
	head := cfb.U16(pic, 4)
	if len(pic) < 68 || head < 68 || head > len(pic) {
		return nil, "", 0, 0, cut
	}
	scale := func(size, thousandths int) int {
		if thousandths == 0 {
			thousandths = 1000
		}
		return size * thousandths / 1000
	}
	width, height = scale(cfb.I16(pic, 28), cfb.U16(pic, 32)), scale(cfb.I16(pic, 30), cfb.U16(pic, 34))
	body := pic[head:]
	if cfb.U16(pic, 6) == 0x66 {
		body = body[min(1+cfb.U8(body, 0), len(body)):]
	}
	odraw.Walk(body, 0, func(r odraw.Record) {
		if r.Kind == 0xF00B {
			for i := range min(r.Instance, len(r.Body)/6) {
				cut.read(cfb.U16(r.Body, i*6)&0x3FFF, cfb.I32(r.Body, i*6+2))
			}
		}
		if data == nil {
			if b, k := odraw.Stored(r, d.main); b != nil {
				data, kind = b, k
			}
		}
	})
	d.spend(len(data) / 2)
	return data, kind, width, height, cut
}

// crop is what is cut off a picture at the top, bottom, left and right, in
// 65536ths of it.
type crop [4]int

func (c *crop) read(option, value int) {
	if option >= 0x100 && option <= 0x103 {
		c[option-0x100] = value
	}
}

// xml gives the cut in thousandths of a percent, as DrawingML counts it.
func (c crop) xml() string {
	if c == (crop{}) {
		return ""
	}
	part := func(n int) int { return max(-65536, min(65536, c[n])) * 100000 / 65536 }
	return fmt.Sprintf(`<a:srcRect l="%d" t="%d" r="%d" b="%d"/>`, part(2), part(0), part(3), part(1))
}

type shape struct {
	picture int // from 1
	kind    int
	fill    string
	line    string
	hasText bool
	cut     crop
	insets  [4]string // of the text box, as attributes
	order   int       // in the drawing, the lowest first
	// Where the position is counted from and how the shape is aligned there,
	// which overrule the anchor: across and down, each plus 1, 0 when unsaid.
	relH, relV, alignH, alignV int

	path        *odraw.Path // an outline of its own
	width, dash int         // of the line
	ends        [2]int      // the kinds of its arrow heads
	turn, flags int         // in 60000ths of a degree; 0x40 and 0x80 flip it
	// Only in a group: its place there, and the shapes and units of a group.
	place, units [4]int
	parts        []part
}

// part is one shape of a group.
type part struct {
	id    int
	shape shape
}

func corners(b []byte) [4]int {
	return [4]int{cfb.I32(b, 0), cfb.I32(b, 4), cfb.I32(b, 8), cfb.I32(b, 12)}
}

func properties(r odraw.Record) map[int]int {
	out := map[int]int{}
	for i := range min(r.Instance, len(r.Body)/6) {
		out[cfb.U16(r.Body, i*6)&0x3FFF] = cfb.I32(r.Body, i*6+2)
	}
	return out
}

// shapes reads the floating drawings, by number, and the pictures they use.
func (d *doc) shapes() (map[int]shape, []odraw.Record) {
	found := map[int]shape{}
	var store []odraw.Record
	art := d.part(50)
	if len(art) < 8 {
		return found, nil
	}
	first := odraw.First(art)
	for _, r := range odraw.Records(first.Body) {
		if r.Kind == 0xF001 {
			store = odraw.Records(r.Body)
		}
	}
	read := func(r odraw.Record) (int, shape) {
		s := shape{line: "000000", fill: "FFFFFF", order: len(found) + 1}
		id, clear := 0, false
		for _, part := range odraw.Records(r.Body) {
			switch part.Kind {
			case 0xF009:
				s.units = corners(part.Body)
			case 0xF00A:
				id, s.kind, s.flags = cfb.U32(part.Body, 0), part.Instance, cfb.U32(part.Body, 4)
			case 0xF00F:
				s.place = corners(part.Body)
			case 0xF00D:
				s.hasText = true
			case 0xF00B, 0xF121, 0xF122: // the options and the two further tables of them
				if long := odraw.Complex(part); s.kind == 19 {
					s.path = odraw.Arc(properties(part), long)
				} else if s.path == nil && odraw.HasPath(s.kind, long) {
					s.path = odraw.Freeform(properties(part), long)
				}
				for i := range min(part.Instance, len(part.Body)/6) {
					value := cfb.U32(part.Body, i*6+2)
					option := cfb.U16(part.Body, i*6) & 0x3FFF
					s.cut.read(option, int(int32(value)))
					switch option {
					case 4:
						s.turn = int((int64(int32(value))*60000>>16%21600000 + 21600000) % 21600000)
					case 0x1CB:
						s.width = value
					case 0x1CE:
						s.dash = value
					case 0x1D0, 0x1D1:
						s.ends[option-0x1D0] = value
					case 0x81, 0x82, 0x83, 0x84: // the text's distance from the edges
						s.insets[option-0x81] = fmt.Sprintf(` %sIns="%d"`, [...]string{"l", "t", "r", "b"}[option-0x81], max(0, int(int32(value))))
					case 0x182: // the opacity of the fill
						clear = value == 0
					case 0x38F:
						s.alignH = value + 1
					case 0x390:
						s.relH = value + 1
					case 0x391:
						s.alignV = value + 1
					case 0x392:
						s.relV = value + 1
					case 0x104:
						s.picture = value
					case 0x181:
						s.fill = colorRef(le.AppendUint32(nil, uint32(value)))
					case 0x1C0:
						s.line = colorRef(le.AppendUint32(nil, uint32(value)))
					case 0x1BF:
						if value&0x100000 != 0 && value&0x10 == 0 {
							s.fill = ""
						}
					case 0x1FF:
						if value&0x80000 != 0 && value&8 == 0 {
							s.line = ""
						}
					case 0x80:
						s.hasText = true
					}
				}
			}
		}
		if clear {
			s.fill = ""
		}
		found[id] = s
		return id, s
	}
	// group keeps the shapes of a group with the first, which stands for it.
	var group func(r odraw.Record, depth int) (int, shape)
	group = func(r odraw.Record, depth int) (id int, all shape) {
		for i, inner := range odraw.Records(r.Body) {
			d.spend(1)
			var n int
			var s shape
			switch {
			case inner.Kind == 0xF004:
				n, s = read(inner)
			case inner.Kind == 0xF003 && depth < 12:
				n, s = group(inner, depth+1)
			default:
				continue
			}
			if i == 0 {
				id, all = n, s
			} else {
				all.parts = append(all.parts, part{n, s})
			}
		}
		found[id] = all
		return id, all
	}
	rest := art[8+len(first.Body):]
	for len(rest) > 9 { // one drawing for the text, one for the headers
		drawing := odraw.First(rest[1:])
		for _, r := range odraw.Records(drawing.Body) {
			switch r.Kind {
			case 0xF003: // holds all the others
				group(r, 0)
			case 0xF004:
				read(r)
			}
		}
		rest = rest[min(9+len(drawing.Body), len(rest)):]
	}
	return found, store
}
