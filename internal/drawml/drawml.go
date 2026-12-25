// Package drawml turns DrawingML shapes, pictures and charts into the drawings
// of a .docx. The converter of .pptx calls it for every element of a page; the
// one of .xlsx calls it for the shapes of a sheet.
package drawml

import (
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// Context is what the names inside one part (a slide, a sheet's drawing) refer to.
type Context struct {
	File  *ooxml.File
	Rels  map[string]ooxml.Rel // of that part
	Theme *ooxml.Theme
	Roles map[string]string // p:clrMap; nil is the usual one
	Doc   *ooxml.Docx       // where pictures and charts go

	// What the caller adds for this page and this element: where the text of a
	// shape takes what it does not say itself, from the closest first.
	Styles []*ooxml.Node // a:lstStyle-shaped nodes: placeholders, p:txStyles, p:defaultTextStyle
	Heirs  []*ooxml.Node // p:sp of the layout's placeholder, then of the master's
	Font   string        // colour from p:style/a:fontRef, last resort for text
	Number int           // the number of this page, for a:fld type="slidenum"
	Tables *ooxml.Node   // ppt/tableStyles.xml
	// Cells gives what stands in a range such as "Sheet1!$A$1:$A$9": the values,
	// their number format, and whether all are numbers. nil without a workbook.
	Cells func(ref string) (values []string, format string, numbers bool)
	// Bottom is where the page ends, 0 when nothing reaches over it: a frame
	// that does would push what follows to the next page.
	Bottom int64

	buf, frames strings.Builder
	rel, steps  int
	turned      spin // of the groups around the element
	size        Box  // of the shape in hand, for its gradient
	inLine      bool // a line is being painted, which takes one colour
	// shortcut: anchorCtr puts the whole text in the middle of its shape; each
	// line is centred here, which differs for left-aligned lines of unequal length.
	middle  bool
	back    *ooxml.Node // the fill of the page, for shapes that take it
	backPh  string
	stacked bool // the text in hand stands one letter under the other
}

// Box is a place on the page in EMU, from the top left corner of the paper.
type Box struct{ X, Y, W, H int64 }

// maxSteps is the work that one element may ask for; a page of a real deck asks
// for a few hundred.
const maxSteps = 20000

// Draw converts sp, pic, cxnSp, grpSp or graphicFrame, of a slide or a sheet.
// box replaces the place that the element itself gives. runs are w:r elements
// for any paragraph of that page; frames are whole w:p elements with a framePr
// (charts), to be put before the first paragraph or table of that page.
func (c *Context) Draw(n *ooxml.Node, box Box) (runs, frames string, err error) {
	c.buf.Reset()
	c.frames.Reset()
	c.steps = 0
	if err := c.element(n, box, nil); err != nil {
		return "", "", err
	}
	return c.buf.String(), c.frames.String(), nil
}

// element draws one node of a shape tree.
func (c *Context) element(n *ooxml.Node, box Box, fill *ooxml.Node) error {
	if n == nil || hidden(n) {
		return nil
	}
	if c.steps++; c.steps > maxSteps {
		return ooxml.ErrTooBig
	}
	switch n.Name {
	case "sp", "cxnSp":
		return c.sp(n, box, fill)
	case "pic":
		return c.pic(n, box)
	case "grpSp", "spTree":
		return c.group(n, box, fill)
	case "graphicFrame":
		return c.frame(n, box)
	}
	return nil // something that does not print, such as p:contentPart
}

// hidden tells whether the user took the element off the page.
func hidden(n *ooxml.Node) bool {
	for _, k := range n.Kids {
		if strings.HasPrefix(k.Name, "nv") {
			return k.Kid("cNvPr").Bool("hidden", false)
		}
	}
	return false
}

// Steps is the work of the last Draw or Diagram, in elements and cells.
func (c *Context) Steps() int { return c.steps }

// Backdrop draws the background of a page: a:p:bgPr or p:bgRef, as a rectangle
// or as a picture over the whole page.
func (c *Context) Backdrop(bg *ooxml.Node, box Box) (string, error) {
	var f *ooxml.Node
	var ph string
	if pr := bg.Kid("bgPr"); pr != nil {
		f = fillOf(pr)
	} else if ref := bg.Kid("bgRef"); ref != nil {
		f = c.styleEntry("bgFillStyleLst", ref.Int("idx", 0)-1000)
		ph, _, _ = c.Theme.Color(ref, c.Roles, "")
	}
	c.back, c.backPh = f, ph
	if f == nil {
		return "", nil
	}
	if f.Name == "blipFill" {
		if id := c.image(f.Kid("blip"), false, false); id != "" {
			return c.anchor(box, c.pictureXML(box, id, srcRect(f.Kid("srcRect"), false, false), "", "")), nil
		}
	}
	c.size = box
	fill, ok := c.fillXML(f, ph, nil, 0)
	if !ok {
		return "", nil
	}
	return c.anchor(box, cellShape(box, fill, `<a:ln><a:noFill/></a:ln>`)), nil
}

// Diagram draws the shape tree of a drawing part, such as that of a SmartArt
// object, at the place that box gives.
func (c *Context) Diagram(tree *ooxml.Node, box Box) (runs, frames string, err error) {
	c.buf.Reset()
	c.frames.Reset()
	c.steps = 0
	if err := c.group(tree, box, nil); err != nil {
		return "", "", err
	}
	return c.buf.String(), c.frames.String(), nil
}

// add takes the runs and frames of a shape.
func (c *Context) add(runs, frames string) {
	c.buf.WriteString(runs)
	c.frames.WriteString(frames)
}

// anchor wraps a graphic in a drawing that floats over the page.
func (c *Context) anchor(box Box, graphic string) string {
	c.rel++
	id := strconv.Itoa(c.rel)
	return `<w:r><w:drawing><wp:anchor distT="0" distB="0" distL="0" distR="0" simplePos="0" relativeHeight="` + id +
		`" behindDoc="1" locked="0" layoutInCell="1" allowOverlap="1"><wp:simplePos x="0" y="0"/>` +
		`<wp:positionH relativeFrom="page"><wp:posOffset>` + num(box.X) + `</wp:posOffset></wp:positionH>` +
		`<wp:positionV relativeFrom="page"><wp:posOffset>` + num(box.Y) + `</wp:posOffset></wp:positionV>` +
		`<wp:extent cx="` + num(max(1, box.W)) + `" cy="` + num(max(1, box.H)) + `"/>` +
		`<wp:effectExtent l="0" t="0" r="0" b="0"/><wp:wrapNone/>` +
		`<wp:docPr id="` + id + `" name="Shape ` + id + `"/><wp:cNvGraphicFramePr/>` +
		`<a:graphic><a:graphicData uri="` + graphicURI(graphic) + `">` + graphic +
		`</a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`
}

func graphicURI(graphic string) string {
	switch {
	case strings.HasPrefix(graphic, "<pic:"):
		return "http://schemas.openxmlformats.org/drawingml/2006/picture"
	case strings.HasPrefix(graphic, "<wps:"):
		return "http://schemas.microsoft.com/office/word/2010/wordprocessingShape"
	}
	return "http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"
}

// frame puts a chart where the page shows it: in a paragraph of its own, with
// the place of the frame given by w:framePr in twentieths of a point.
func (c *Context) framePage(box Box, inline string) string {
	if c.Bottom > 0 {
		box.H = min(box.H, c.Bottom-box.Y)
	}
	return `<w:p><w:pPr><w:framePr w:w="` + num(max(1, tw(box.W))) + `" w:h="` + num(max(1, tw(box.H))) +
		`" w:hRule="exact" w:hAnchor="page" w:vAnchor="page" w:x="` + num(tw(box.X)) + `" w:y="` + num(tw(box.Y)) +
		`"/><w:spacing w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/></w:rPr></w:pPr>` + inline + `</w:p>`
}

// inline is a drawing that follows the text, which is all a chart can be.
func (c *Context) inline(box Box, data string) string {
	c.rel++
	id := strconv.Itoa(c.rel)
	return `<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="` + num(max(1, box.W)) +
		`" cy="` + num(max(1, box.H)) + `"/><wp:effectExtent l="0" t="0" r="0" b="0"/><wp:docPr id="` + id + `" name="Chart ` + id +
		`"/><wp:cNvGraphicFramePr/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart">` +
		`<c:chart r:id="` + data + `"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`
}

// The units of a page: 1 pt is 12700 EMU and 20 twentieths of a point.
func tw(emu int64) int64 {
	if emu < 0 {
		return -((-emu + 635/2) / 635)
	}
	return (emu + 635/2) / 635
}

// limit keeps a number from a hostile file inside what a page can hold.
func limit(v int64) int64 { return max(-1<<30, min(1<<30, v)) }

func num(v int64) string { return strconv.FormatInt(v, 10) }

// textOf gives the text of an element, or "" when there is none.
func textOf(n *ooxml.Node) string {
	if n == nil {
		return ""
	}
	return n.Text
}

func esc(s string) string { return ooxml.Escape(s) }

// int reads a number the way the files write them, with a bound.
func intOf(n *ooxml.Node, name string, def int64) int64 { return limit(n.Int(name, def)) }

// mut reads a mutator of a colour, from 0 to 1.
func mut(n *ooxml.Node, name string, def int64) float64 {
	return float64(n.Int(name, def)) / 100000
}
