// Package pptxdocx turns .pptx into .docx: one page for each slide, with the
// shapes of the slide as drawings, its charts as charts and its tables as cells.
package pptxdocx

import (
	"bytes"
	"errors"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/drawml"
	"github.com/itsgiahung/topdf/internal/ooxml"
)

// ErrPassword means the file is not a package but one with a password.
var ErrPassword = errors.New("pptx: the file has a password")

// The bounds of a hostile file: a real deck of a hundred slides asks for about
// a thousand elements.
const (
	maxSlides = 1200
	maxWork   = 200000
	maxBody   = 128 << 20 // of the document text, where a master repeats on every slide
)

// oleMagic starts every file that is not a package but a compound file, which
// is what a presentation with a password becomes.
var oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0}

// ToDocx converts a presentation into a document with one page for each slide.
func ToDocx(pptx []byte) (docx []byte, err error) {
	defer func() {
		if recover() != nil {
			docx, err = nil, ooxml.ErrBroken
		}
	}()
	if len(pptx) >= len(oleMagic) && bytes.HasPrefix(pptx, oleMagic) {
		return nil, ErrPassword
	}
	file, err := ooxml.Open(pptx)
	if err != nil {
		return nil, err
	}
	d := &deck{file: file, doc: &ooxml.Docx{}, themes: map[string]*ooxml.Theme{}, parts: map[string]*part{}}
	if err := d.read(); err != nil {
		return nil, err
	}
	for i, s := range d.slides {
		d.last = i == len(d.slides)-1
		if err := d.page(s); err != nil {
			if err == ooxml.ErrTooBig {
				return nil, err
			}
			d.doc.Body.WriteString(pageText("", d.size, d.last))
		}
	}
	if len(d.slides) == 0 {
		d.doc.Body.WriteString(pageText("", d.size, true))
	}
	return d.doc.Bytes(nil)
}

// part is one XML part of the package, with the names it holds.
type part struct {
	node *ooxml.Node
	rels map[string]ooxml.Rel
}

// deck is a presentation that is being turned into a document.
type deck struct {
	file  *ooxml.File
	doc   *ooxml.Docx
	pres  *ooxml.Node
	rels  map[string]ooxml.Rel
	style *ooxml.Node // p:defaultTextStyle
	table *ooxml.Node // ppt/tableStyles.xml

	slides []*slide
	size   [2]int64
	last   bool
	themes map[string]*ooxml.Theme
	parts  map[string]*part // layouts and masters, which many slides share
	work   int
}

// slide is one page of the deck.
type slide struct {
	part
	number int
}

// read finds the presentation, its slides and the parts that all pages share.
func (d *deck) read() error {
	root, err := d.file.Rels("")
	if err != nil {
		return err
	}
	name := "ppt/presentation.xml"
	for _, r := range root {
		if r.Type == "officeDocument" {
			name = r.Target
		}
	}
	if d.pres, err = d.file.XML(name); err != nil {
		return err
	}
	if d.pres == nil {
		return ooxml.ErrBroken
	}
	if d.rels, err = d.file.Rels(name); err != nil {
		return err
	}
	d.style = d.pres.Kid("defaultTextStyle")
	tableName := "ppt/tableStyles.xml"
	for _, r := range d.rels {
		if r.Type == "tableStyles" {
			tableName = r.Target
		}
	}
	d.table, _ = d.file.XML(tableName)

	sz := d.pres.Kid("sldSz")
	d.size = [2]int64{
		clampN(intOf(sz, "cx", 9144000), 1<<16, 1<<30),
		clampN(intOf(sz, "cy", 6858000), 1<<16, 1<<30),
	}

	ids := d.pres.Kid("sldIdLst").All("sldId")
	if len(ids) > maxSlides {
		return ooxml.ErrTooBig
	}
	var shown, hidden []*slide
	for i, id := range ids {
		rel, ok := d.rels[id.RID("id")]
		if !ok || rel.Type != "slide" {
			continue
		}
		s := &slide{number: i + 1}
		node, err := d.file.XML(rel.Target)
		if err == ooxml.ErrTooBig {
			return err
		}
		if node == nil {
			continue
		}
		s.node = node
		s.rels, _ = d.file.Rels(rel.Target)
		if node.Bool("show", true) {
			shown = append(shown, s)
		} else {
			hidden = append(hidden, s)
		}
	}
	d.slides = shown
	if len(shown) == 0 {
		d.slides = hidden
	}
	return nil
}

// page writes the page of one slide: its background, the shapes of the master
// and of the layout, then its own.
func (d *deck) page(s *slide) error {
	if s.node == nil || s.node.Name != "sld" {
		return ooxml.ErrBroken
	}
	layout := d.related(s.rels, "slideLayout")
	master := d.master(layout)
	c := &drawml.Context{
		File:   d.file,
		Rels:   s.rels,
		Theme:  d.theme(master),
		Roles:  rolesOf(master, s.node),
		Doc:    d.doc,
		Tables: d.table,
		Number: s.number,
	}

	var runs, frames strings.Builder
	box := drawml.Box{W: d.size[0], H: d.size[1]}
	if bg := background(s, layout, master); bg != nil {
		c.Rels = bg.rels
		r, err := c.Backdrop(bg.node, box)
		if err != nil {
			return err
		}
		runs.WriteString(r)
	}

	if s.node.Bool("showMasterSp", true) {
		for _, p := range []*part{master, layout} {
			if p == nil || p == master && !treeNode(layout).Bool("showMasterSp", true) {
				continue
			}
			c.Rels = p.rels
			r, f, err := d.shapes(c, shapeTree(p), layout, master, false)
			if err != nil {
				return err
			}
			runs.WriteString(r)
			frames.WriteString(f)
		}
	}
	c.Rels = s.rels
	r, f, err := d.shapes(c, shapeTree(&s.part), layout, master, true)
	if err != nil {
		return err
	}
	runs.WriteString(r)
	frames.WriteString(f)

	d.doc.Body.WriteString(frames.String())
	d.doc.Body.WriteString(pageText(runs.String(), d.size, d.last))
	return nil
}

// shapes draws the shapes of one shape tree.
func (d *deck) shapes(c *drawml.Context, tree *ooxml.Node, layout, master *part, own bool) (string, string, error) {
	var runs, frames strings.Builder
	if tree == nil { // damaged
		return "", "", nil
	}
	for _, k := range tree.Kids {
		switch k.Name {
		case "nvGrpSpPr", "grpSpPr", "extLst":
			continue
		}
		if d.work++; d.work > maxWork {
			return "", "", ooxml.ErrTooBig
		}
		if err := d.shape(c, k, layout, master, own, &runs, &frames); err != nil {
			return "", "", err
		}
	}
	return runs.String(), frames.String(), nil
}

// shape draws one element of a shape tree, with what it takes from the layout
// and the master.
func (d *deck) shape(c *drawml.Context, k *ooxml.Node, layout, master *part, own bool, runs, frames *strings.Builder) error {
	ph := placeholderOf(k)
	if ph != nil && !own {
		return nil // the placeholders of a master or a layout belong to the slide
	}
	if ph != nil {
		laySp := matchPlaceholder(shapeTree(layout), ph)
		typ := placeholderType(ph)
		if lay := placeholderOf(laySp); lay != nil {
			typ = placeholderType(lay) // a slide often gives only the index
		}
		masSp := masterPlaceholder(shapeTree(master), typ)
		c.Heirs = heirList(laySp, masSp)
		c.Styles = d.styleChain(laySp, masSp, master, typ)
	} else {
		c.Heirs = nil
		// PowerPoint takes the text of a box from the file before the master.
		c.Styles = []*ooxml.Node{d.style, treeNode(master).Kid("txStyles", "otherStyle")}
	}

	if isDiagram(k) {
		r, err := d.diagram(c, k)
		if err != nil {
			return err
		}
		runs.WriteString(r)
		return nil
	}
	r, f, err := c.Draw(k, drawml.Box{})
	if d.work += c.Steps(); d.doc.Body.Len()+runs.Len()+len(r) > maxBody {
		return ooxml.ErrTooBig
	}
	if err != nil {
		if err == ooxml.ErrTooBig {
			return err
		}
		return nil // a broken shape is skipped, the rest still prints
	}
	runs.WriteString(r)
	frames.WriteString(f)
	return nil
}

// styleChain is where the text of a shape takes what it does not say itself.
func (d *deck) styleChain(laySp, masSp *ooxml.Node, master *part, typ string) []*ooxml.Node {
	tx := treeNode(master).Kid("txStyles")
	out := []*ooxml.Node{laySp.Kid("txBody", "lstStyle"), masSp.Kid("txBody", "lstStyle")}
	switch typ {
	case "title", "ctrTitle":
		out = append(out, tx.Kid("titleStyle"))
	case "body", "subTitle", "obj":
		out = append(out, tx.Kid("bodyStyle"))
	default:
		out = append(out, tx.Kid("otherStyle"))
	}
	return append(out, d.style)
}

// related follows the first relationship of a part that leads to a part with a
// shape tree, such as the layout of a slide or the master of a layout.
func (d *deck) related(rels map[string]ooxml.Rel, kind string) *part {
	for _, r := range rels {
		if r.Type != kind {
			continue
		}
		if p, ok := d.parts[r.Target]; ok {
			return p
		}
		var p *part
		if node, err := d.file.XML(r.Target); node != nil && err == nil {
			sub, _ := d.file.Rels(r.Target)
			p = &part{node: node, rels: sub}
		}
		d.parts[r.Target] = p
		return p
	}
	return nil
}

func (d *deck) master(layout *part) *part {
	if layout == nil {
		return nil
	}
	return d.related(layout.rels, "slideMaster")
}

// theme reads the theme of a master, once for each part.
func (d *deck) theme(master *part) *ooxml.Theme {
	if master == nil {
		return fallbackTheme()
	}
	for _, r := range master.rels {
		if r.Type != "theme" {
			continue
		}
		if t, ok := d.themes[r.Target]; ok {
			return t
		}
		t, err := ooxml.ReadTheme(d.file, r.Target)
		if err != nil || t == nil {
			continue
		}
		d.themes[r.Target] = t
		return t
	}
	return fallbackTheme()
}

// fallbackTheme is the theme of Office, for a file that has none.
func fallbackTheme() *ooxml.Theme {
	return &ooxml.Theme{
		Major: "Calibri Light", Minor: "Calibri",
		Colors: map[string]string{
			"dk1": "000000", "lt1": "FFFFFF", "dk2": "44546A", "lt2": "E7E6E6",
			"accent1": "4472C4", "accent2": "ED7D31", "accent3": "A5A5A5",
			"accent4": "FFC000", "accent5": "5B9BD5", "accent6": "70AD47",
			"hlink": "0563C1", "folHlink": "954F72",
		},
	}
}

// background gives the p:bg of the slide, else of its layout, else of the master,
// with the names of the part it comes from.
func background(s *slide, layout, master *part) *place {
	for _, p := range []*part{&s.part, layout, master} {
		if p == nil {
			continue
		}
		if bg := treeNode(p).Kid("cSld", "bg"); bg != nil {
			return &place{node: bg, rels: p.rels}
		}
	}
	return nil
}

// place is a node with the names that its part holds.
type place struct {
	node *ooxml.Node
	rels map[string]ooxml.Rel
}

// rolesOf gives the colour map of the master, unless the slide overrides it.
func rolesOf(master *part, s *ooxml.Node) map[string]string {
	if ovr := s.Kid("clrMapOvr", "overrideClrMapping"); ovr != nil {
		return attrsOf(ovr)
	}
	return attrsOf(treeNode(master).Kid("clrMap"))
}

// pageText writes the paragraph that holds the drawings of a page and ends its
// section. It is tiny, so that it never adds a page of its own. The section of
// the last page stands after the paragraph: a section that ends inside a
// paragraph would leave an empty page of the default size behind it.
func pageText(runs string, size [2]int64, last bool) string {
	orient := ""
	if size[0] > size[1] {
		orient = ` w:orient="landscape"`
	}
	sect := `<w:sectPr><w:pgSz w:w="` + strconv.FormatInt(twips(size[0]), 10) +
		`" w:h="` + strconv.FormatInt(twips(size[1]), 10) + `"` + orient + `/>` +
		`<w:pgMar w:top="0" w:right="0" w:bottom="0" w:left="0" w:header="0" w:footer="0" w:gutter="0"/></w:sectPr>`
	head := `<w:p><w:pPr><w:spacing w:line="20" w:lineRule="exact"/><w:rPr><w:sz w:val="2"/></w:rPr>`
	if last {
		return head + `</w:pPr>` + runs + `</w:p>` + sect
	}
	return head + sect + `</w:pPr>` + runs + `</w:p>`
}
