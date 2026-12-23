package pptxdocx

// SmartArt: the shapes of a diagram are held in a drawing part of its own, made
// of ordinary shapes. The data part of the object names it.

import (
	"encoding/xml"
	"errors"
	"strconv"

	"github.com/itsgiahung/topdf/internal/drawml"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// diagram draws a SmartArt object from its drawing part, at the place of its
// frame on the page.
func (d *deck) diagram(c *drawml.Context, frame *ooxml.Node) (string, error) {
	gd := frame.Kid("graphic", "graphicData")
	rel, ok := c.Rels[gd.Kid("relIds").RID("dm")]
	if !ok {
		return "", nil
	}
	// The data part names the drawing by a relationship of the slide.
	data, err := d.file.XML(rel.Target)
	if errors.Is(err, ooxml.ErrTooBig) {
		return "", err
	}
	name := ""
	for _, e := range data.Kid("extLst").All("ext") {
		if r := c.Rels[e.Kid("dataModelExt").Attr("relId")]; r.Type == "diagramDrawing" {
			name = r.Target
		}
	}
	if name == "" {
		return "", nil
	}
	root, err := d.file.XML(name)
	if err != nil {
		if errors.Is(err, ooxml.ErrTooBig) {
			return "", err
		}
		return "", nil
	}
	tree := root.Kid("spTree")
	if tree == nil {
		return "", nil
	}
	x := frame.Kid("xfrm")
	box := drawml.Box{
		X: intOf(x.Kid("off"), "x", 0), Y: intOf(x.Kid("off"), "y", 0),
		W: intOf(x.Kid("ext"), "cx", 0), H: intOf(x.Kid("ext"), "cy", 0),
	}
	runs, _, err := c.Diagram(childSpace(tree, box), box)
	return runs, err
}

// childSpace says that the shapes count from the corner of the frame, in its units.
func childSpace(tree *ooxml.Node, box drawml.Box) *ooxml.Node {
	pr := &ooxml.Node{Name: "grpSpPr", Kids: []*ooxml.Node{{Name: "xfrm", Kids: []*ooxml.Node{
		point("chOff", 0, 0), size("chExt", box.W, box.H),
	}}}}
	return &ooxml.Node{Name: "spTree", Kids: append([]*ooxml.Node{pr}, tree.Kids...)}
}

func point(name string, x, y int64) *ooxml.Node {
	return &ooxml.Node{Name: name, Attrs: []xml.Attr{
		{Name: xml.Name{Local: "x"}, Value: strconv.FormatInt(x, 10)},
		{Name: xml.Name{Local: "y"}, Value: strconv.FormatInt(y, 10)},
	}}
}

func size(name string, w, h int64) *ooxml.Node {
	return &ooxml.Node{Name: name, Attrs: []xml.Attr{
		{Name: xml.Name{Local: "cx"}, Value: strconv.FormatInt(w, 10)},
		{Name: xml.Name{Local: "cy"}, Value: strconv.FormatInt(h, 10)},
	}}
}
