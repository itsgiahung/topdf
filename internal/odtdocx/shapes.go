package odtdocx

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/itsgiahung/topdf/internal/odppptx"
)

var (
	shapeRe = regexp.MustCompile(`(?s)<p:sp>.*?</p:sp>|<p:pic>.*?</p:pic>`)
	spPrRe  = regexp.MustCompile(`(?s)<p:spPr>(.*)</p:spPr>`)
	boxRe   = regexp.MustCompile(`<a:off x="(-?\d+)" y="(-?\d+)"/><a:ext cx="(\d+)" cy="(\d+)"/>`)
	relRe   = regexp.MustCompile(`Id="([^"]+)" Type="[^"]*" Target="\.\./media/([^"]+)"`)
	embedRe = regexp.MustCompile(`r:embed="([^"]+)"`)
	cNvRe   = regexp.MustCompile(`<p:cNvPr id="\d+"`)
)

// outline writes a shape that needs more than a preset in a box: an outline of
// points, a turned one or a group. odppptx draws those for slides already; only
// the wrapping and the words are Word's. "" leaves the shape to frame.
func (d *doc) outline(n, props *node) (string, error) {
	switch n.name {
	case "polygon", "polyline", "path", "connector", "ellipse", "circle", "custom-shape", "g":
	case "rect", "line", "caption", "measure": // frame draws these well unless turned
		if n.a("draw:transform") == "" {
			return "", nil
		}
	default:
		return "", nil
	}
	if d.numbers == nil {
		d.number()
	}
	i, known := d.numbers[n]
	if !known || d.shapes == nil {
		return "", nil
	}
	xml, x, y, w, h := d.shapes.Draw(i)
	d.work -= len(xml) >> 12
	found := shapeRe.FindAllString(xml, -1)
	if len(found) == 0 {
		return "", nil
	}
	d.media(xml)

	// The words come from the file again, to keep their styles; they belong to
	// the outlines that had words, in order.
	var worded []*node
	var leaves func(*node)
	leaves = func(k *node) {
		if k.name == "g" {
			for _, c := range k.kids {
				if odppptx.Drawn(c.name) {
					leaves(c)
				}
			}
		} else if k.kid("image") == nil && k.kid("table") == nil && hasWords(k) {
			worded = append(worded, k)
		}
	}
	leaves(n)

	var parts []string
	var at spot
	for _, s := range found {
		var box spot
		if m := boxRe.FindStringSubmatch(s); m != nil {
			pt := func(v string) float64 { f, _ := strconv.ParseFloat(v, 64); return f / 12700 }
			box = spot{x: pt(m[1]), y: pt(m[2]), w: pt(m[3]), h: pt(m[4])}
		}
		s = embedRe.ReplaceAllStringFunc(s, func(e string) string {
			return `r:embed="` + d.rids[embedRe.FindStringSubmatch(e)[1]] + `"`
		})
		at = box
		if strings.HasPrefix(s, "<p:pic>") {
			if strings.Contains(s, `r:embed=""`) {
				continue
			}
			s = cNvRe.ReplaceAllStringFunc(s, func(string) string { return fmt.Sprintf(`<p:cNvPr id="%d"`, d.out.ID()) })
			s = strings.ReplaceAll(s, "<p:nvPr/>", "")
			parts = append(parts, strings.NewReplacer("<p:", "<pic:", "</p:", "</pic:").Replace(s))
			continue
		}
		looks := spPrRe.FindStringSubmatch(s)
		if looks == nil {
			continue
		}
		words := "<wps:bodyPr/>"
		if strings.Contains(s, "<p:txBody>") && len(worded) > 0 {
			leaf := worded[0]
			worded = worded[1:]
			text := leaf
			if tb := leaf.kid("text-box"); tb != nil {
				text = tb
			}
			style := d.merged("graphic", leaf.a("draw:style-name"), true)
			pad := padding(style)
			body, err := d.apart(&node{kids: textOf(text)}, box.w-pad[0]-pad[2])
			if err != nil {
				return "", err
			}
			_, grows := length(text.a("fo:min-height"))
			grows = grows || text == leaf && style.a("draw:auto-grow-height") == "true"
			words = `<wps:txbx><w:txbxContent>` + string(body) + `</w:txbxContent></wps:txbx>` + bodyPr(style, pad, grows)
		}
		parts = append(parts, `<wps:wsp><wps:cNvSpPr/><wps:spPr>`+looks[1]+`</wps:spPr>`+words+`</wps:wsp>`)
	}

	var graphic, uri string
	switch {
	case len(parts) == 0:
		return "", nil
	case len(parts) > 1:
		at = spot{x: float64(x) / 12700, y: float64(y) / 12700, w: float64(w) / 12700, h: float64(h) / 12700}
		uri = "http://schemas.microsoft.com/office/word/2010/wordprocessingGroup"
		graphic = fmt.Sprintf(`<wpg:wgp><wpg:cNvGrpSpPr/><wpg:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/><a:chOff x="%d" y="%d"/><a:chExt cx="%d" cy="%d"/></a:xfrm></wpg:grpSpPr>`,
			w, h, x, y, w, h) + strings.Join(parts, "") + `</wpg:wgp>`
	case strings.HasPrefix(parts[0], "<pic:"):
		uri, graphic = "http://schemas.openxmlformats.org/drawingml/2006/picture", parts[0]
	default:
		uri, graphic = "http://schemas.microsoft.com/office/word/2010/wordprocessingShape", parts[0]
	}
	return d.anchor(n, n, props, at, `<a:graphic><a:graphicData uri="`+uri+`">`+graphic+`</a:graphicData></a:graphic>`), nil
}

// number counts the drawings of the body as odppptx.ReadShapes does.
func (d *doc) number() {
	d.numbers = map[*node]int{}
	var walk func(*node)
	walk = func(n *node) {
		for _, k := range n.kids {
			switch {
			case k.name == "#text":
			case odppptx.Drawn(k.name):
				d.numbers[k] = len(d.numbers)
			default:
				walk(k)
			}
		}
	}
	if body := d.root.kid("body"); body != nil {
		walk(body)
	}
	d.shapes, _ = odppptx.ReadShapes(d.f) // without it the simple drawing remains
}

// media puts the pictures that the outlines name into the document.
func (d *doc) media(xml string) {
	for _, m := range embedRe.FindAllStringSubmatch(xml, -1) {
		if _, ok := d.rids[m[1]]; ok {
			continue
		}
		if d.rids == nil {
			d.rids = map[string]string{}
		}
		parts := d.shapes.Media()
		for _, r := range relRe.FindAllStringSubmatch(d.shapes.Rels(), -1) {
			if _, ok := d.rids[r[1]]; !ok {
				d.rids[r[1]] = d.out.Picture("shapes/"+r[2], parts[r[2]])
			}
		}
	}
}

func hasWords(n *node) bool {
	for _, k := range n.kids {
		switch k.name {
		case "#text":
			if strings.TrimSpace(k.text) != "" {
				return true
			}
		case "title", "desc", "glue-point", "enhanced-geometry", "event-listeners":
		default:
			if hasWords(k) {
				return true
			}
		}
	}
	return false
}

// control shows what a field of a form holds, in a box with a line around it.
func (d *doc) control(n *node, at spot) (string, error) {
	f := d.form(n.a("draw:control"))
	if f == nil || f.a("form:printable") == "false" {
		return "", nil
	}
	on := func(keys ...string) bool {
		for _, k := range keys {
			if v := f.a(k); v != "" {
				return v == "checked" || v == "true"
			}
		}
		return false
	}
	value := f.a("form:current-value")
	if value == "" {
		value = f.a("form:value")
	}
	switch f.name {
	case "text", "textarea", "formatted-text", "combobox", "date", "time", "number", "file":
	case "button", "fixed-text", "frame":
		value = f.a("form:label")
	case "checkbox":
		mark := "☐ "
		if on("form:current-state", "form:state") {
			mark = "☑ "
		}
		value = mark + f.a("form:label")
	case "radio":
		mark := "○ "
		if on("form:current-selected", "form:selected") {
			mark = "● "
		}
		value = mark + f.a("form:label")
	case "listbox":
		var picked []string
		for _, current := range [2]string{"form:current-selected", "form:selected"} {
			for _, o := range f.kidsOf("option") {
				if o.a(current) == "true" {
					picked = append(picked, o.a("form:label"))
				}
			}
			if picked != nil {
				break
			}
		}
		value = strings.Join(picked, "\n")
	default: // hidden, image and grid show no text of their own
		return "", nil
	}
	var lines []*node
	for i, line := range strings.Split(value, "\n") {
		if i == 200 {
			break
		}
		p := &node{name: "p", attr: map[string]string{"text:style-name": n.a("draw:text-style-name")}}
		p.kids = []*node{{name: "#text", text: line}}
		lines = append(lines, p)
	}
	body, err := d.apart(&node{kids: lines}, at.w-4)
	if err != nil {
		return "", err
	}
	return shapeXML(at, `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/><a:ln w="6350"><a:solidFill><a:srgbClr val="000000"/></a:solidFill></a:ln>`,
		`<wps:txbx><w:txbxContent>`+string(body)+`</w:txbxContent></wps:txbx><wps:bodyPr anchor="ctr" lIns="25400" tIns="0" rIns="25400" bIns="0"/>`), nil
}

// form finds a control of office:forms by the id that its drawing names; the
// forms of headers and footers stand in styles.xml.
func (d *doc) form(id string) *node {
	if d.forms == nil {
		d.forms = map[string]*node{}
		var walk func(n *node, inside bool)
		walk = func(n *node, inside bool) {
			if inside {
				for _, key := range [2]string{"form:id", "xml:id"} {
					if v := n.a(key); v != "" {
						d.forms[v] = n
					}
				}
			}
			for _, k := range n.kids {
				walk(k, inside || k.name == "forms")
			}
		}
		walk(d.root, false)
		for _, m := range d.masters {
			for _, n := range []*node{m.header, m.headerLeft, m.headerFirst, m.footer, m.footerLeft, m.footerFirst} {
				if n != nil {
					walk(n, false)
				}
			}
		}
	}
	return d.forms[id]
}
