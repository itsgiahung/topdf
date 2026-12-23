package odppptx

import (
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Shapes draws the shapes and pictures of a spreadsheet, which OpenDocument
// writes just as those of a presentation.
type Shapes struct {
	p   *page
	all []*nd
}

// Drawn tells whether an element of a name draws something. Shapes numbers
// those of the body that are not inside another one.
func Drawn(name string) bool {
	switch name {
	case "frame", "g", "custom-shape", "rect", "ellipse", "circle", "line", "polyline",
		"polygon", "path", "connector", "caption", "measure", "text-box":
		return true
	}
	return false
}

// ReadShapes finds the shapes of a file.
func ReadShapes(f *ooxml.File) (*Shapes, error) {
	d := &doc{file: f, shapesOnly: true, deck: &deck{media: map[string]string{}}}
	if err := d.parts(); err != nil {
		return nil, err
	}
	s := &Shapes{p: &page{d: d, s: &outSlide{}}}
	var walk func(n *nd)
	walk = func(n *nd) {
		for _, k := range n.kids {
			if Drawn(k.name) {
				s.all = append(s.all, k)
			} else {
				walk(k)
			}
		}
	}
	if body := d.content.find("office:body"); body != nil {
		walk(body)
	}
	return s, nil
}

// Draw gives shape number i as DrawingML, and the box around it in EMU; "" is
// one that shows nothing.
func (s *Shapes) Draw(i int) (xml string, x, y, w, h int64) {
	if i < 0 || i >= len(s.all) {
		return "", 0, 0, 0, 0
	}
	s.p.s.body.Reset()
	s.p.s.box = place{}
	if s.p.element(s.all[i]) != nil {
		return "", 0, 0, 0, 0
	}
	b := s.p.s.box
	return s.p.s.body.String(), b.x, b.y, b.w, b.h
}

// Rels gives the relationships that the pictures drawn so far need, and Media
// their parts, by the name that follows "../media/".
func (s *Shapes) Rels() string { return s.p.s.rels.String() }

func (s *Shapes) Media() map[string][]byte {
	out := map[string][]byte{}
	for _, entry := range s.p.d.deck.order {
		name, part, _ := strings.Cut(entry, "\x00")
		out[name], _ = s.p.d.file.Part(part)
	}
	return out
}

// covers makes the box around everything drawn hold another place.
func (s *outSlide) covers(pl place) {
	pl = pl.bounds()
	if s.box.w == 0 && s.box.h == 0 {
		s.box = pl
		return
	}
	x, y := min(s.box.x, pl.x), min(s.box.y, pl.y)
	s.box = place{x: x, y: y, w: max(s.box.x+s.box.w, pl.x+pl.w) - x, h: max(s.box.y+s.box.h, pl.y+pl.h) - y}
}
