package odppptx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/ooxml"
)

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

const (
	nsAll = ` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"` +
		` xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	relOpen = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	relOurs = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
	// clrMap is the usual map from the colour names of a file to a theme.
	clrMap = `<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2"` +
		` accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4"` +
		` accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>`
)

// deck is the .pptx while it is being written.
type deck struct {
	slides []*outSlide
	media  map[string]string // part of the .odp → name of the media part seen
	order  []string          // "name\x00part" of each media part, in order
	charts [][]byte          // chart parts, in order
}

// outSlide is one p:sld: what its shape tree holds and the names inside it.
type outSlide struct {
	bg     string
	body   strings.Builder
	rels   strings.Builder
	ids    map[string]string // part of the .odp → rId
	n      int
	box    place // around all that is drawn
	hidden bool
}

// id gives a number for the next element of a slide.
func (s *outSlide) id() int {
	s.n++
	return s.n
}

// rel names a media part from one slide, adding it to the package the first
// time that any slide asks for it.
func (d *deck) rel(s *outSlide, data []byte, part string) string {
	kind := imageKind(data)
	if kind == "" {
		return ""
	}
	name, ok := d.media[part]
	if !ok {
		name = "image" + strconv.Itoa(len(d.order)+1) + "." + kind
		d.media[part] = name
		d.order = append(d.order, name+"\x00"+part)
	}
	if s.ids == nil {
		s.ids = map[string]string{}
	}
	if id, ok := s.ids[part]; ok {
		return id
	}
	s.n++
	id := "rId" + strconv.Itoa(s.n)
	s.ids[part] = id
	fmt.Fprintf(&s.rels, `<Relationship Id="%s" Type="%simage" Target="../media/%s"/>`, id, relOurs, name)
	return id
}

// imageKind names the type of a picture by the first bytes of it, or "" when no
// Office file may hold it.
func imageKind(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n")):
		return "png"
	case bytes.HasPrefix(b, []byte("\xFF\xD8\xFF")):
		return "jpeg"
	case bytes.HasPrefix(b, []byte("GIF8")):
		return "gif"
	case bytes.HasPrefix(b, []byte("BM")):
		return "bmp"
	case len(b) > 44 && string(b[40:44]) == " EMF":
		return "emf"
	case bytes.HasPrefix(b, []byte("\xD7\xCD\xC6\x9A")):
		return "wmf"
	}
	return ""
}

// picture gives the bytes of a picture part of the .odp, if it is one. A part
// is unpacked once, however many shapes ask for it.
func (d *doc) picture(part string) ([]byte, bool) {
	if data, ok := d.pics[part]; ok {
		return data, data != nil
	}
	data, err := d.file.Part(part)
	if err != nil || len(data) == 0 || imageKind(data) == "" {
		d.pics[part] = nil
		return nil, false
	}
	d.pics[part] = data
	return data, true
}

// pack writes the package.
func (d *doc) pack() ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	var failed error
	put := func(name string, text ...[]byte) {
		f, err := z.Create(name)
		for _, t := range text {
			if err == nil {
				_, err = f.Write(t)
			}
		}
		if err != nil {
			failed = err
		}
	}

	ctl := `ContentType="application/vnd.openxmlformats-officedocument.presentationml.`
	var types strings.Builder
	types.WriteString(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>`)
	for _, k := range [][2]string{{"png", "png"}, {"jpeg", "jpeg"}, {"gif", "gif"}, {"bmp", "bmp"}, {"emf", "x-emf"}, {"wmf", "x-wmf"}} {
		types.WriteString(`<Default Extension="` + k[0] + `" ContentType="image/` + k[1] + `"/>`)
	}
	types.WriteString(`<Override PartName="/ppt/presentation.xml" ` + ctl + `presentation.main+xml"/>`)
	types.WriteString(`<Override PartName="/ppt/slideMasters/slideMaster1.xml" ` + ctl + `slideMaster+xml"/>`)
	types.WriteString(`<Override PartName="/ppt/slideLayouts/slideLayout1.xml" ` + ctl + `slideLayout+xml"/>`)
	for i := range d.deck.slides {
		types.WriteString(`<Override PartName="/ppt/slides/slide` + strconv.Itoa(i+1) + `.xml" ` + ctl + `slide+xml"/>`)
	}
	for i := range d.deck.charts {
		fmt.Fprintf(&types, `<Override PartName="/ppt/charts/chart%d.xml" ContentType="application/vnd.openxmlformats-officedocument.drawingml.chart+xml"/>`, i+1)
	}
	types.WriteString(`</Types>`)
	put("[Content_Types].xml", []byte(types.String()))

	put("_rels/.rels", []byte(xmlHead+relOpen+`<Relationship Id="rId1" Type="`+relOurs+
		`officeDocument" Target="ppt/presentation.xml"/></Relationships>`))

	var presRels strings.Builder
	presRels.WriteString(xmlHead + relOpen + `<Relationship Id="rId1" Type="` + relOurs +
		`slideMaster" Target="slideMasters/slideMaster1.xml"/>`)
	for i := range d.deck.slides {
		fmt.Fprintf(&presRels, `<Relationship Id="rId%d" Type="%sslide" Target="slides/slide%d.xml"/>`, i+2, relOurs, i+1)
	}
	presRels.WriteString(`</Relationships>`)
	put("ppt/_rels/presentation.xml.rels", []byte(presRels.String()))

	var list strings.Builder
	list.WriteString(`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst>`)
	for i := range d.deck.slides {
		fmt.Fprintf(&list, `<p:sldId id="%d" r:id="rId%d"/>`, 256+i, i+2)
	}
	list.WriteString(`</p:sldIdLst>`)
	put("ppt/presentation.xml", []byte(xmlHead+`<p:presentation`+nsAll+`>`+list.String()+
		`<p:sldSz cx="`+num(clamp(d.size[0]))+`" cy="`+num(clamp(d.size[1]))+`"/>`+
		`<p:notesSz cx="6858000" cy="9144000"/></p:presentation>`))

	put("ppt/slideMasters/_rels/slideMaster1.xml.rels", []byte(xmlHead+relOpen+
		`<Relationship Id="rId1" Type="`+relOurs+`slideLayout" Target="../slideLayouts/slideLayout1.xml"/></Relationships>`))
	put("ppt/slideMasters/slideMaster1.xml", []byte(xmlHead+`<p:sldMaster`+nsAll+`><p:cSld>`+emptyTree()+
		`</p:cSld>`+clrMap+`<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`))

	put("ppt/slideLayouts/_rels/slideLayout1.xml.rels", []byte(xmlHead+relOpen+
		`<Relationship Id="rId1" Type="`+relOurs+`slideMaster" Target="../slideMasters/slideMaster1.xml"/></Relationships>`))
	put("ppt/slideLayouts/slideLayout1.xml", []byte(xmlHead+`<p:sldLayout`+nsAll+
		` type="blank" preserve="1"><p:cSld>`+emptyTree()+`</p:cSld></p:sldLayout>`))

	for i, s := range d.deck.slides {
		n := strconv.Itoa(i + 1)
		show := ""
		if s.hidden {
			show = ` show="0"`
		}
		put("ppt/slides/slide"+n+".xml", []byte(xmlHead+`<p:sld`+nsAll+show+`><p:cSld>`+s.bg+
			shapeTree(s.body.String())+`</p:cSld></p:sld>`))
		put("ppt/slides/_rels/slide"+n+".xml.rels", []byte(xmlHead+relOpen+s.rels.String()+
			`<Relationship Id="layout" Type="`+relOurs+`slideLayout" Target="../slideLayouts/slideLayout1.xml"/></Relationships>`))
	}
	for i, xml := range d.deck.charts {
		put("ppt/charts/chart"+strconv.Itoa(i+1)+".xml", xml)
	}
	for _, entry := range d.deck.order {
		name, part, _ := strings.Cut(entry, "\x00")
		data, _ := d.file.Part(part)
		put("ppt/media/"+name, data)
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	if failed != nil {
		return nil, failed
	}
	if out.Len() > 256<<20 {
		return nil, ooxml.ErrTooBig
	}
	return out.Bytes(), nil
}

// emptyTree is a shape tree with nothing in it.
func emptyTree() string { return shapeTree("") }

// groupFrame is the frame of a shape tree: it holds no children, so it is flat.
const groupFrame = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>` +
	`<p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/>` +
	`<a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`

// shapeTree wraps what a slide holds.
func shapeTree(body string) string { return `<p:spTree>` + groupFrame + body + `</p:spTree>` }
