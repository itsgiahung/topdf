// Package odppptx turns .odp presentations into .pptx ones. Everything is
// flattened onto each slide: one empty layout, one empty master, and every
// property written where it is used, so nothing has to be looked up elsewhere.
package odppptx

import (
	"bytes"
	"errors"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

// ErrPassword means the file is not a package but one with a password.
var ErrPassword = errors.New("odp: the file has a password")

// The bounds of a hostile file: a real deck of a hundred slides asks for about
// thirty thousand elements.
const (
	maxPages = 1200
	maxWork  = 300000
	maxNodes = 1_200_000
	maxDepth = 120
)

// ToPptx converts a presentation. Only what shows on paper is kept.
func ToPptx(odp []byte) (pptx []byte, err error) {
	defer func() {
		if recover() != nil {
			pptx, err = nil, ooxml.ErrBroken
		}
	}()
	f, err := ooxml.Open(odp)
	if err != nil {
		return nil, err
	}
	if m, _ := f.Part("META-INF/manifest.xml"); bytes.Contains(m, []byte("encryption-data")) {
		return nil, ErrPassword
	}
	d := &doc{file: f}
	if err := d.read(); err != nil {
		return nil, err
	}
	if err := d.pages(); err != nil {
		return nil, err
	}
	return d.pack()
}

// doc is one presentation while it is being turned into slides.
type doc struct {
	file    *ooxml.File
	content *nd              // office:document-content
	styles  *nd              // office:document-styles, nil when the file has none
	sheet   map[string]*nd   // style, list style and master page by their name
	def     map[string]*nd   // style:default-style by family
	fonts   map[string]*nd   // font face name → its element
	grad    map[string]*nd   // draw:gradient
	opac    map[string]*nd   // draw:opacity
	images  map[string]*nd   // draw:fill-image
	hatch   map[string]*nd   // draw:hatch
	dash    map[string]*nd   // draw:stroke-dash
	mark    map[string]*nd   // draw:marker
	cache   map[string]chain // style name → its parents
	pics    map[string][]byte
	page    []*nd      // draw:page, in order
	size    [2]float64 // the page, in EMU
	master  *nd        // the master page that the last page used
	firstM  *nd        // the first master page of the file, for a page that names none
	deck    *deck
	nodes   int
	work    int
	// shapesOnly is set for a spreadsheet, which makes its charts itself.
	shapesOnly bool
}

// read finds the XML parts and the pages.
func (d *doc) read() error {
	if err := d.parts(); err != nil {
		return err
	}
	for _, p := range d.content.find("office:body", "office:presentation").all("draw:page") {
		if len(d.page) == maxPages {
			return ooxml.ErrTooBig
		}
		d.page = append(d.page, p)
	}
	if len(d.page) == 0 {
		return ooxml.ErrBroken
	}
	return nil
}

// parts finds the two XML parts and everything they name.
func (d *doc) parts() error {
	d.nodes = maxNodes
	body, err := d.file.Part("content.xml")
	if err != nil {
		return err
	}
	if body == nil {
		return ooxml.ErrBroken
	}
	if d.content, err = parse(body, &d.nodes); err != nil {
		return err
	}
	if data, err := d.file.Part("styles.xml"); err != nil {
		return err
	} else if data != nil {
		if d.styles, err = parse(data, &d.nodes); err != nil {
			return err
		}
	}
	d.sheet = map[string]*nd{}
	d.def = map[string]*nd{}
	d.fonts = map[string]*nd{}
	d.grad = map[string]*nd{}
	d.opac = map[string]*nd{}
	d.images = map[string]*nd{}
	d.hatch = map[string]*nd{}
	d.dash = map[string]*nd{}
	d.mark = map[string]*nd{}
	d.cache = map[string]chain{}
	d.pics = map[string][]byte{}
	for _, root := range []*nd{d.content, d.styles} {
		d.index(root.find("office:font-face-decls"))
	}
	// The automatic styles of the content part win over those of the styles part,
	// which win over the common ones.
	for _, root := range []*nd{d.styles, d.content} {
		d.index(root.find("office:styles"))
		d.index(root.find("office:automatic-styles"))
		d.index(root.find("office:master-styles"))
	}
	masters := d.styles.find("office:master-styles")
	for _, m := range masters.all("master-page") {
		if name := m.a("style:name"); name != "" {
			d.sheet[name] = m
			if d.firstM == nil {
				d.firstM = m
			}
		}
	}
	return nil
}

// index takes what one of the style sections holds.
func (d *doc) index(set *nd) {
	if set == nil {
		return
	}
	for _, k := range set.kids {
		name := k.a("style:name")
		switch k.name {
		case "style", "list-style":
			if name != "" && len(d.sheet) <= 100000 {
				d.sheet[name] = k
			}
		case "default-style":
			if fam := k.a("style:family"); fam != "" {
				d.def[fam] = k
			}
		case "page-layout", "master-page":
			if name != "" {
				d.sheet[name] = k
			}
		case "font-face":
			d.fonts[name] = k
		case "gradient":
			d.grad[k.a("draw:name")] = k
		case "opacity":
			d.opac[k.a("draw:name")] = k
		case "fill-image":
			d.images[k.a("draw:name")] = k
		case "hatch":
			d.hatch[k.a("draw:name")] = k
		case "stroke-dash":
			d.dash[k.a("draw:name")] = k
		case "marker":
			d.mark[k.a("draw:name")] = k
		}
	}
}

// pages renders every page of the presentation.
func (d *doc) pages() error {
	d.deck = &deck{media: map[string]string{}}
	if d.work += len(d.page); d.work > maxWork {
		return ooxml.ErrTooBig
	}
	if err := d.metrics(); err != nil {
		return err
	}
	for i := range d.page {
		if err := d.render(d.page[i], i+1); err != nil {
			if err == ooxml.ErrTooBig {
				return err
			}
			// A broken page is left blank, the rest still prints.
			d.deck.slides = append(d.deck.slides, &outSlide{hidden: d.isHidden(i)})
		}
		if d.work > maxWork {
			return ooxml.ErrTooBig
		}
	}
	return nil
}

// isHidden says whether a page is marked hidden, which a reader honours.
func (d *doc) isHidden(i int) bool { return d.page[i].a("presentation:visibility") == "hidden" }

// metrics reads the size of the paper from the layout of the first page.
func (d *doc) metrics() error {
	d.size = [2]float64{9144000, 6858000}
	for _, p := range d.page {
		lay := d.sheet[d.masterOf(p).a("style:page-layout-name")]
		pr := lay.find("style:page-layout-properties")
		w, okw := length(pr.a("fo:page-width"), 0)
		h, okh := length(pr.a("fo:page-height"), 0)
		if okw && okh && w > 0 && h > 0 {
			d.size = [2]float64{w, h}
			return nil
		}
	}
	return nil
}

// masterOf gives the master page that a page names, or the first one of the
// file, whose order is the same from one run to the next.
func (d *doc) masterOf(p *nd) *nd {
	if m := d.sheet[p.a("draw:master-page-name")]; m != nil {
		return m
	}
	return d.firstM
}
