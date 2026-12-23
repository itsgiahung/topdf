package msppt

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	header       = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	relationship = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	namespaces   = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
		`xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	groupXfrm = `<a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm>`
	emptyTree = `<p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr>` + groupXfrm + `</p:grpSpPr></p:spTree>`
)

// writer collects the parts of the .pptx.
type writer struct {
	parts map[string][]byte
	links map[string][]string // relationships, by part
	media map[string]string   // names of the pictures already kept
	part  string              // the part being written
	size  int
}

func (w *writer) file(name string, body []byte) {
	w.size += len(body)
	if w.parts[name] == nil {
		w.parts[name] = body
	}
}

// link adds a relationship to the part being written and gives its number.
func (w *writer) link(kind, target string) string {
	w.links[w.part] = append(w.links[w.part], fmt.Sprintf(`Type="%s%s" Target="%s"`, relationship, kind, target))
	return "rId" + strconv.Itoa(len(w.links[w.part]))
}

// picture keeps a picture and gives the relationship that names it.
func (w *writer) picture(img image) string {
	if name, ok := w.media[string(img.data)]; ok {
		return w.link("image", "../media/"+name)
	}
	name := fmt.Sprintf("image%d.%s", len(w.media)+1, img.kind)
	w.media[string(img.data)] = name
	w.file("ppt/media/"+name, img.data)
	return w.link("image", "../media/"+name)
}

// write packs the presentation as a .pptx.
func (p *ppt) write() ([]byte, error) {
	w := &writer{parts: map[string][]byte{}, links: map[string][]string{}, media: map[string]string{}, part: "presentation"}
	for i, page := range p.pages {
		w.part = "slides/slide" + strconv.Itoa(i+1) + ".xml"
		w.links[w.part] = []string{fmt.Sprintf(`Type="%sslideLayout" Target="../slideLayouts/slideLayout1.xml"`, relationship)}
		background := ""
		if page.back.image != nil {
			background = w.picture(*page.back.image)
		}
		images := make([]string, len(page.pictures))
		for n, one := range page.pictures {
			images[n] = w.picture(one.image)
		}
		w.file("ppt/"+w.part, []byte(p.slideXML(page, i+1, background, images)))
		if w.size > maxOutput {
			return nil, errors.New("msppt: the presentation would be too large")
		}
	}

	master := strconv.Itoa(len(p.pages) + 1)
	var ids, links []string
	for i := range p.pages {
		ids = append(ids, fmt.Sprintf(`<p:sldId id="%d" r:id="rId%d"/>`, 255+i, i+1))
		links = append(links, fmt.Sprintf(`Type="%sslide" Target="slides/slide%d.xml"`, relationship, i+1))
	}
	links = append(links, fmt.Sprintf(`Type="%sslideMaster" Target="slideMasters/slideMaster1.xml"`, relationship))
	w.file("ppt/presentation.xml", []byte(header+`<p:presentation `+namespaces+`><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId`+
		master+`"/></p:sldMasterIdLst><p:sldIdLst>`+strings.Join(ids, "")+`</p:sldIdLst><p:sldSz cx="`+
		strconv.Itoa(emu(p.width))+`" cy="`+strconv.Itoa(emu(p.height))+`"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`))
	w.file("ppt/_rels/presentation.xml.rels", relationships(links))

	w.file("ppt/slideMasters/slideMaster1.xml", []byte(header+`<p:sldMaster `+namespaces+`><p:cSld>`+emptyTree+
		`</p:cSld><p:clrMap accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" bg1="lt1" bg2="lt2" folHlink="folHlink" hlink="hlink" tx1="dk1" tx2="dk2"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst>`+
		`<p:txStyles><p:titleStyle>`+masterLevel+`</p:titleStyle><p:bodyStyle>`+masterLevel+`</p:bodyStyle><p:otherStyle>`+masterLevel+`</p:otherStyle></p:txStyles></p:sldMaster>`))
	w.file("ppt/slideMasters/_rels/slideMaster1.xml.rels", relationships([]string{
		`Type="` + relationship + `slideLayout" Target="../slideLayouts/slideLayout1.xml"`,
		`Type="` + relationship + `theme" Target="../theme/theme1.xml"`}))

	w.file("ppt/slideLayouts/slideLayout1.xml", []byte(header+`<p:sldLayout `+namespaces+` type="blank" preserve="1"><p:cSld name="Blank">`+emptyTree+
		`</p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`))
	w.file("ppt/slideLayouts/_rels/slideLayout1.xml.rels", relationships([]string{
		`Type="` + relationship + `slideMaster" Target="../slideMasters/slideMaster1.xml"`}))

	w.file("ppt/theme/theme1.xml", []byte(theme))
	w.file("_rels/.rels", relationships([]string{`Type="` + relationship + `officeDocument" Target="ppt/presentation.xml"`}))
	w.file("[Content_Types].xml", []byte(p.contentTypes()))

	out := p.pack(w)
	if len(out) > maxOutput {
		return nil, errors.New("msppt: the presentation would be too large")
	}
	return out, nil
}

// relationships writes the relationships of one part.
func relationships(links []string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, l := range links {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" %s/>`, i+1, l)
	}
	b.WriteString(`</Relationships>`)
	return []byte(b.String())
}

// contentTypes lists what every part of the package is.
func (p *ppt) contentTypes() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	for _, one := range [][2]string{{"png", "image/png"}, {"jpeg", "image/jpeg"}, {"jpg", "image/jpeg"},
		{"gif", "image/gif"}, {"bmp", "image/bmp"}, {"tiff", "image/tiff"}, {"emf", "image/x-emf"}, {"wmf", "image/x-wmf"}} {
		fmt.Fprintf(&b, `<Default Extension="%s" ContentType="%s"/>`, one[0], one[1])
	}
	base := "application/vnd.openxmlformats-officedocument."
	overrides := [][2]string{
		{"/ppt/presentation.xml", base + "presentationml.presentation.main+xml"},
		{"/ppt/slideMasters/slideMaster1.xml", base + "presentationml.slideMaster+xml"},
		{"/ppt/slideLayouts/slideLayout1.xml", base + "presentationml.slideLayout+xml"},
		{"/ppt/theme/theme1.xml", base + "theme+xml"},
	}
	for i := range p.pages {
		overrides = append(overrides, [2]string{"/ppt/slides/slide" + strconv.Itoa(i+1) + ".xml", base + "presentationml.slide+xml"})
	}
	for _, one := range overrides {
		fmt.Fprintf(&b, `<Override PartName="%s" ContentType="%s"/>`, one[0], one[1])
	}
	b.WriteString(`</Types>`)
	return b.String()
}

// pack writes the parts of the package as a zip.
func (p *ppt) pack(w *writer) []byte {
	for name, links := range w.links {
		dir, base, found := strings.Cut(name, "/")
		if !found {
			w.file("ppt/_rels/"+name+".rels", relationships(links))
			continue
		}
		w.file("ppt/"+dir+"/_rels/"+base+".rels", relationships(links))
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	names := make([]string, 0, len(w.parts))
	for name := range w.parts {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		body := w.parts[name]
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			continue
		}
		f.Write(body)
	}
	z.Close()
	return out.Bytes()
}

// slideXML writes one slide, with everything a reader needs on it.
func (p *ppt) slideXML(page slide, number int, background string, images []string) string {
	backgrounds, foregrounds := []string{}, []string{}
	for i, shape := range page.shapes {
		id := i + 2
		place := xfrmBox(shape.box, shape.rotation)
		xml := fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s %d"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm%s>`, id, escape(shape.preset), id, xfrmAttributes(shape.rotation, shape.flipH, shape.flipV))
		xml += fmt.Sprintf(`<a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`, emu(place.left), emu(place.top), emu(place.width), emu(place.height))
		xml += geomXML(shape.preset, shape.path, shape.adjust, shape.fill)
		xml += paintXML(shape.paint, shape.fill, shape.pattern, shape.back)
		xml += lineXML(shape.line, shape.dash, shape.lineWidth, shape.head, shape.tail, "", "")
		xml += "</p:spPr></p:sp>"
		switch {
		case shape.fromMaster:
			backgrounds = append(backgrounds, xml)
		case shape.fill != "" && shape.width*shape.height >= 1_000_000:
			backgrounds = append(backgrounds, xml)
		default:
			foregrounds = append(foregrounds, xml)
		}
	}
	var texts []string
	for i, b := range page.boxes {
		id := len(page.shapes) + i + 2
		fill := paintXML(b.paint, b.fill, b.pattern, b.back)
		line := lineXML(b.line, b.dash, b.lineWidth, b.head, b.tail, "", "")
		anchor := ""
		if b.anchor != "" {
			anchor = ` anchor="` + b.anchor + `"`
		}
		autofit := ""
		if b.fitShape {
			autofit = "<a:spAutoFit/>"
		} else if b.autoFit {
			autofit = "<a:normAutofit/>"
		}
		wrap := "square"
		if !b.wrap {
			wrap = "none"
		}
		var insets strings.Builder
		for i, name := range []string{"lIns", "tIns", "rIns", "bIns"} {
			if b.insets[i].ok {
				fmt.Fprintf(&insets, ` %s="%d"`, name, b.insets[i].v)
			}
		}
		place := xfrmBox(b.box, b.rotation)
		texts = append(texts, fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Text Box %d"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>%s%s%s</p:spPr><p:txBody><a:bodyPr wrap="%s"%s%s>%s</a:bodyPr><a:lstStyle/>%s</p:txBody></p:sp>`,
			id, id-1, xfrmAttributes(b.rotation, b.flipH, b.flipV), emu(place.left), emu(place.top), emu(place.width), emu(place.height),
			geomXML(escape(b.preset), b.path, b.adjust, b.fill), fill, line, wrap, anchor, insets.String(), autofit, paragraphs(b, id, number)))
	}
	footers := footerShapes(page.footer, p.width, p.height, number, len(page.shapes)+len(page.boxes)+2)
	var base, overlay []string
	for i, one := range page.pictures {
		id := len(page.shapes) + len(page.boxes) + len(footers) + i + 2
		crop := ""
		if one.crop != [4]int{} {
			crop = fmt.Sprintf(`<a:srcRect l="%d" t="%d" r="%d" b="%d"/>`, one.crop[0], one.crop[1], one.crop[2], one.crop[3])
		}
		stretch := `<a:stretch><a:fillRect/></a:stretch>`
		if one.image.kind == "wmf" || one.image.kind == "emf" {
			stretch = "<a:stretch/>"
		}
		transparent := ""
		if one.transparent != "" {
			transparent = `<a:clrChange useA="1"><a:clrFrom><a:srgbClr val="` + one.transparent +
				`"/></a:clrFrom><a:clrTo><a:srgbClr val="` + one.transparent + `"><a:alpha val="0"/></a:srgbClr></a:clrTo></a:clrChange>`
		}
		place := xfrmBox(one.box, one.rotation)
		xml := fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s">%s</a:blip>%s%s</p:blipFill><p:spPr><a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/>%s</p:spPr></p:pic>`,
			id, id, images[i], transparent, crop, stretch, xfrmAttributes(one.rotation, one.flipH, one.flipV),
			emu(place.left), emu(place.top), emu(place.width), emu(place.height),
			lineXML(one.line, one.dash, one.lineWidth, nil, nil, "", ""))
		if one.width*one.height >= 1_000_000 {
			base = append(base, xml)
		} else {
			overlay = append(overlay, xml)
		}
	}
	show := ""
	if page.hidden {
		show = ` show="0"`
	}
	body := backgroundXML(page.back, background) + "<p:spTree><p:nvGrpSpPr><p:cNvPr id=\"1\" name=\"\"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>" +
		strings.Join(backgrounds, "") + strings.Join(base, "") + strings.Join(foregrounds, "") + strings.Join(overlay, "") +
		strings.Join(texts, "") + strings.Join(footers, "") + "</p:spTree>"
	return header + "<p:sld " + namespaces + show + "><p:cSld>" + body + "</p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>"
}

// backgroundXML paints what a slide has under its objects.
func backgroundXML(b background, image string) string {
	switch {
	case image != "":
		return `<p:bg><p:bgPr><a:blipFill dpi="0" rotWithShape="1"><a:blip r:embed="` + image +
			`"/><a:stretch><a:fillRect/></a:stretch></a:blipFill><a:effectLst/></p:bgPr></p:bg>`
	case b.color != "" && b.end != "":
		stops := `<a:gs pos="0"><a:srgbClr val="` + b.color + `"/></a:gs>`
		if b.gradient == 7 {
			stops += `<a:gs pos="50000"><a:srgbClr val="` + b.end + `"/></a:gs>`
		}
		stops += `<a:gs pos="100000"><a:srgbClr val="` + b.end + `"/></a:gs>`
		angle := 2700000
		if b.angle != 0 {
			angle = b.angle
		}
		return `<p:bg><p:bgPr><a:gradFill rotWithShape="0"><a:gsLst>` + stops + `</a:gsLst><a:lin ang="` +
			strconv.Itoa(angle) + `" scaled="1"/></a:gradFill><a:effectLst/></p:bgPr></p:bg>`
	case b.color != "":
		return `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="` + b.color +
			`"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`
	}
	return ""
}

// footerShapes writes the date, the footer and the slide number.
func footerShapes(value *headerFooter, width, height, number, first int) []string {
	if value == nil {
		return nil
	}
	var out []string
	if value.header != "" {
		out = append(out, fieldShape(first+len(out), "Header", box{288, 96, width - 576, 240}, value.header, "ctr", "", nil))
	}
	if value.dateAuto || value.date != "" {
		words := value.date
		field := ""
		if value.dateAuto {
			words, field = fieldValue("datetime1", number), "datetime1"
		}
		out = append(out, fieldShape(first+len(out), "Date", box{288, height - 336, 1440, 240}, words, "l", field, value.datePlace))
	}
	if value.footer != "" {
		out = append(out, fieldShape(first+len(out), "Footer", box{1728, height - 336, max(576, width-3456), 240}, value.footer, "ctr", "", value.footerPlace))
	}
	if value.showNumber {
		out = append(out, fieldShape(first+len(out), "Slide Number", box{width - 864, height - 336, 576, 240}, strconv.Itoa(number), "r", "slidenum", value.numberPlace))
	}
	return out
}

// fieldShape writes a shape whose words are a field, in the place of a master's
// place when the file has one.
func fieldShape(id int, name string, place box, value, alignment, field string, template *textBox) string {
	look := run{text: value, size: 10}
	if template != nil && len(template.content.runs) > 0 {
		look = template.content.runs[0]
	}
	properties := runXML(look)
	run := "<a:r>" + properties + `<a:t xml:space="preserve">` + escape(value) + "</a:t></a:r>"
	if field != "" {
		run = fmt.Sprintf(`<a:fld id="{00000000-0000-0000-0000-%012d}" type="%s">`, id, field) +
			fieldLook(properties) + "<a:t>" + escape(value) + "</a:t></a:fld>"
	}
	var shapeProperties, bodyProperties string
	if template == nil {
		shapeProperties = fmt.Sprintf(`<a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/>`,
			emu(place.left), emu(place.top), emu(place.width), emu(place.height))
		bodyProperties = `<a:bodyPr wrap="square"/>`
	} else {
		fitted := xfrmBox(template.box, template.rotation)
		fill := paintXML(template.paint, template.fill, template.pattern, template.back)
		line := lineXML(template.line, template.dash, template.lineWidth, template.head, template.tail, "", "")
		shapeProperties = fmt.Sprintf(`<a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="%s"><a:avLst/></a:prstGeom>%s%s`,
			xfrmAttributes(template.rotation, template.flipH, template.flipV),
			emu(fitted.left), emu(fitted.top), emu(fitted.width), emu(fitted.height), escape(template.preset), fill, line)
		wrap := "square"
		if !template.wrap {
			wrap = "none"
		}
		anchor := ""
		if template.anchor != "" {
			anchor = ` anchor="` + template.anchor + `"`
		}
		var insets strings.Builder
		for i, side := range []string{"lIns", "tIns", "rIns", "bIns"} {
			if template.insets[i].ok {
				fmt.Fprintf(&insets, ` %s="%d"`, side, template.insets[i].v)
			}
		}
		autofit := ""
		if template.fitShape {
			autofit = "<a:spAutoFit/>"
		} else if template.autoFit {
			autofit = "<a:normAutofit/>"
		}
		bodyProperties = fmt.Sprintf(`<a:bodyPr wrap="%s"%s%s>%s</a:bodyPr>`, wrap, anchor, insets.String(), autofit)
		if align := stringAt(template.content.aligns, 0); align != "" {
			alignment = align
		}
	}
	return fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr>%s</p:spPr><p:txBody>%s<a:lstStyle/><a:p><a:pPr algn="%s"><a:buNone/></a:pPr>%s</a:p></p:txBody></p:sp>`,
		id, name, shapeProperties, bodyProperties, alignment, run)
}
