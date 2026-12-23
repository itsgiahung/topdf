package msxls

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/itsgiahung/topdf/internal/cfb"
	"github.com/itsgiahung/topdf/internal/odraw"
)

// picture is one picture of the store of the workbook.
type picture struct {
	data []byte
	kind string
}

// rect is a place on a sheet, in pixels from its corner.
type rect struct{ left, top, right, bottom float64 }

// shape is a drawing of a sheet.
type shape struct {
	place  rect
	kind   int // the kind of OfficeArt shape
	flags  int
	object int // its OBJ record, from 0; -1 for none
	props  map[int]int
	path   *odraw.Path // an outline of its own
}

// object is what an OBJ record says of a shape, with the text of its TXO.
type object struct {
	kind  int
	text  []uint16
	runs  []run
	align int
}

// art joins the drawing records of a sheet, leaving out the CONTINUE records
// that hold the text of a TXO record.
func art(all []record) []byte {
	var out []byte
	text := false
	for _, r := range all {
		switch r.kind {
		case recDrawing:
			out = append(out, r.body...)
			text = false
		case recTxo:
			text = cfb.U16(r.body, 10) > 0
		case recContinue:
			if !text {
				out = append(out, r.body...)
			}
		}
	}
	return out
}

// readPictures takes the pictures out of the store of the workbook, in the
// order the drawings name them, from 1.
func (b *book) readPictures() {
	odraw.Walk(b.group, 0, func(r odraw.Record) {
		if r.Kind != 0xF007 {
			return
		}
		data, kind := odraw.Stored(r, nil)
		b.spend(len(data)/2 + 1)
		b.pics = append(b.pics, picture{data, kind})
	})
}

// shapes lists the shapes of a drawing, in the order of the file. A shape in a
// group has its place in the units of that group.
func (b *book) shapes(s *sheet, data []byte) []shape {
	var out []shape
	objects := 0
	grid := s.grid()
	var walk func(data []byte, depth int, outer rect, units rect)
	walk = func(data []byte, depth int, outer, units rect) {
		first := true
		for _, r := range odraw.Records(data) {
			b.spend(1)
			switch r.Kind {
			case 0xF002: // the drawing
				if depth < 12 {
					walk(r.Body, depth+1, outer, units)
				}
			case 0xF003: // a group: its first shape gives its place and units
				if depth < 12 {
					walk(r.Body, depth+1, outer, units)
				}
			case 0xF004:
				sh := shape{object: -1, place: outer}
				var own rect
				group := false
				for _, r := range odraw.Records(r.Body) {
					d := r.Body
					switch r.Kind {
					case 0xF009:
						group = true
						own = rect{float64(cfb.I32(d, 0)), float64(cfb.I32(d, 4)), float64(cfb.I32(d, 8)), float64(cfb.I32(d, 12))}
					case 0xF00A:
						sh.kind, sh.flags = r.Instance, cfb.U32(d, 4)
					case 0xF00B:
						sh.props = properties(r)
						if long := odraw.Complex(r); odraw.HasPath(sh.kind, long) {
							sh.path = odraw.Freeform(sh.props, long)
						}
					case 0xF00F:
						in := rect{float64(cfb.I32(d, 0)), float64(cfb.I32(d, 4)), float64(cfb.I32(d, 8)), float64(cfb.I32(d, 12))}
						sh.place = in.inside(outer, units)
					case 0xF010:
						if len(d) >= 18 {
							at := func(n int) int { return cfb.U16(d, n) }
							sh.place = rect{grid.x(at(2), at(4)), grid.y(at(6), at(8)), grid.x(at(10), at(12)), grid.y(at(14), at(16))}
						}
					case 0xF011:
						sh.object = objects
						objects++
					}
				}
				switch {
				case group && first:
					outer, units = sh.place, own
				case !group:
					out = append(out, sh)
				}
				first = false
			}
		}
	}
	walk(data, 0, rect{}, rect{})
	return out
}

// inside turns a place in the units of a group into one on the sheet.
func (r rect) inside(outer, units rect) rect {
	x := func(v float64) float64 {
		if units.right == units.left {
			return outer.left
		}
		return outer.left + (v-units.left)*(outer.right-outer.left)/(units.right-units.left)
	}
	y := func(v float64) float64 {
		if units.bottom == units.top {
			return outer.top
		}
		return outer.top + (v-units.top)*(outer.bottom-outer.top)/(units.bottom-units.top)
	}
	return rect{x(r.left), y(r.top), x(r.right), y(r.bottom)}
}

func properties(r odraw.Record) map[int]int {
	out := map[int]int{}
	for i := range min(r.Instance, len(r.Body)/6) {
		out[cfb.U16(r.Body, i*6)&0x3FFF] = cfb.U32(r.Body, i*6+2)
	}
	return out
}

// readObjects lists the OBJ records of a sheet, with the text that the TXO record
// after each of them holds.
func (b *book) readObjects(all []record) []object {
	var out []object
	for i, r := range all {
		switch {
		case r.kind == recObj:
			o := object{}
			if cfb.U16(r.body, 0) == 0x15 {
				o.kind = cfb.U16(r.body, 4)
			}
			out = append(out, o)
		case r.kind == recTxo && len(out) > 0:
			o := &out[len(out)-1]
			o.align = cfb.U16(r.body, 0)
			o.text, o.runs = b.objectText(all, i)
		}
	}
	return out
}

// objectText reads the text of a TXO record, which follows in CONTINUE records
// that each start with the flag for the width of their characters, and then the
// fonts, in a record of their own.
func (b *book) objectText(all []record, i int) (text []uint16, runs []run) {
	left, fonts := cfb.U16(all[i].body, 10), cfb.U16(all[i].body, 12)
	for i++; i < len(all) && all[i].kind == recContinue; i++ {
		d := all[i].body
		if left <= 0 {
			for at := 0; at+8 <= min(len(d), fonts); at += 8 {
				runs = append(runs, run{cfb.U16(d, at), cfb.U16(d, at+2)})
			}
			break
		}
		if len(d) == 0 {
			continue
		}
		wide := 1 + int(d[0]&1)
		for at := 1; at+wide <= len(d) && left > 0; at += wide {
			if wide == 2 {
				text = append(text, uint16(cfb.U16(d, at)))
			} else {
				text = append(text, uint16(d[at]))
			}
			left--
		}
	}
	b.spend(len(text) / 4)
	return text, runs
}

// grid holds where each column and row of a sheet starts, in pixels.
type grid struct{ cols, rows []float64 }

// grid measures a sheet. Rows after the last one named have the usual height.
func (s *sheet) grid() grid {
	g := grid{cols: []float64{0}, rows: []float64{0}}
	for col := range 256 {
		width := float64(s.usualWidth()) / 256
		if info, ok := s.cols[col]; ok {
			width = float64(info.width) / 256
			if info.hidden {
				width = 0
			}
		}
		g.cols = append(g.cols, g.cols[col]+float64(int(width*7+0.5)))
	}
	last := 0
	for row := range s.rows {
		last = max(last, row+1)
	}
	for row := range last {
		height := float64(max(s.height, 0))
		if s.height <= 0 {
			height = 255
		}
		if info, ok := s.rows[row]; ok {
			if info.height > 0 {
				height = float64(info.height)
			}
			if info.hidden {
				height = 0
			}
		}
		g.rows = append(g.rows, g.rows[row]+height/15)
	}
	usual := 17.0
	if s.height > 0 {
		usual = float64(s.height) / 15
	}
	for len(g.rows) <= 65536 {
		g.rows = append(g.rows, g.rows[len(g.rows)-1]+usual)
	}
	return g
}

// usualWidth is the width of a column that no record names, in 1/256 of a digit.
func (s *sheet) usualWidth() int {
	switch {
	case s.std > 0:
		return s.std
	case s.def > 0: // without the 5 pixels around the digits
		return s.def*256 + 5*256/7
	}
	return 8*256 + 5*256/7
}

// x and y give a place that is dx/1024 into a column, or dy/256 into a row.
func (g grid) x(col, dx int) float64 {
	col = min(col, len(g.cols)-2)
	return g.cols[col] + float64(min(dx, 1024))/1024*(g.cols[col+1]-g.cols[col])
}

func (g grid) y(row, dy int) float64 {
	row = min(row, len(g.rows)-2)
	return g.rows[row] + float64(min(dy, 256))/256*(g.rows[row+1]-g.rows[row])
}

// anchor starts a drawing at a place of the sheet.
func (g grid) anchor(r rect) string {
	corner := func(tag string, x, y float64) string {
		find := func(edges []float64, v float64) (int, int) {
			n, exact := slices.BinarySearch(edges, max(v, 0))
			if !exact {
				n--
			}
			n = min(max(n, 0), len(edges)-2)
			return n, int((max(v, 0) - edges[n]) * 9525)
		}
		col, dx := find(g.cols, x)
		row, dy := find(g.rows, y)
		return "<xdr:" + tag + "><xdr:col>" + itoa(col) + "</xdr:col><xdr:colOff>" + itoa(dx) + "</xdr:colOff><xdr:row>" +
			itoa(row) + "</xdr:row><xdr:rowOff>" + itoa(dy) + "</xdr:rowOff></xdr:" + tag + ">"
	}
	return "<xdr:twoCellAnchor>" + corner("from", min(r.left, r.right), min(r.top, r.bottom)) + corner("to", max(r.left, r.right), max(r.top, r.bottom))
}

// drawings writes what a sheet draws on itself: its pictures, its charts and
// its shapes. It says whether it wrote anything.
func (b *book) drawings(s *sheet) bool {
	own := primary(s.all)
	data, charts := art(own), b.chartList(s.all)
	if s.kind == 2 {
		data = nil
	}
	if len(data) == 0 && len(charts) == 0 {
		return false
	}
	list, objs := b.shapes(s, data), b.readObjects(own)
	g := s.grid()
	o := &b.out
	o.drawings++
	name := "xl/drawings/drawing" + itoa(o.drawings) + ".xml"
	outer := o.part
	o.part = name
	var body strings.Builder
	// The charts follow the objects that show them, in the same order.
	chartOf := map[int]int{}
	for i, one := range objs {
		if one.kind == 5 {
			chartOf[i] = len(chartOf)
		}
	}
	for _, sh := range list {
		if sh.flags&8 != 0 || sh.flags&0x400 != 0 { // deleted, or the background
			continue
		}
		one := object{}
		if sh.object >= 0 && sh.object < len(objs) {
			one = objs[sh.object]
		}
		if n, ok := chartOf[sh.object]; ok {
			if n < len(charts) {
				body.WriteString(b.chartFrame(g.anchor(sh.place), charts[n]))
			}
		} else if n := sh.props[0x104]; n > 0 && n <= len(b.pics) {
			if b.pics[n-1].data != nil {
				body.WriteString(b.picture(g, sh, b.pics[n-1]))
			}
		} else {
			body.WriteString(b.drawn(g, sh, one))
		}
	}
	if s.kind == 2 && len(charts) > 0 { // the chart fills the page
		place := rect{0, 0, 600, 850}
		if s.page.options&2 == 0 {
			place = rect{0, 0, 900, 600}
		}
		body.WriteString(b.chartFrame(g.anchor(place), charts[0]))
	}
	o.part = outer
	if body.Len() == 0 {
		o.drawings--
		return false
	}
	o.files[name] = []byte(header + `<xdr:wsDr xmlns:xdr="` + xdrNS + `" xmlns:a="` + drawNS +
		`" xmlns:c="` + chartNS + `" xmlns:r="` + docRelNS + `">` + body.String() + `</xdr:wsDr>`)
	o.override(name, "application/vnd.openxmlformats-officedocument.drawing+xml")
	o.rel("drawing", "../drawings/drawing"+itoa(o.drawings)+".xml")
	return true
}

// turned writes how a shape is turned and mirrored.
func (sh shape) turned() string {
	out := "<a:xfrm"
	if angle := int(int32(sh.props[4])) * 60000 >> 16; angle != 0 {
		out += ` rot="` + itoa((angle%21600000+21600000)%21600000) + `"`
	}
	if sh.flags&0x40 != 0 {
		out += ` flipH="1"`
	}
	if sh.flags&0x80 != 0 {
		out += ` flipV="1"`
	}
	r := sh.place
	size := func(a, b float64) string { return itoa(int(max(a-b, b-a) * 9525)) }
	return out + `><a:off x="` + itoa(int(r.left*9525)) + `" y="` + itoa(int(r.top*9525)) + `"/><a:ext cx="` + size(r.left, r.right) + `" cy="` + size(r.top, r.bottom) + `"/></a:xfrm>`
}

// picture writes one picture of the store, where the file puts it.
func (b *book) picture(g grid, sh shape, p picture) string {
	o := &b.out
	name := o.media[string(p.data)]
	if name == "" {
		o.pictures++
		name = "image" + itoa(o.pictures) + "." + p.kind
		o.media[string(p.data)] = name
		o.files["xl/media/"+name] = p.data
	}
	o.ids++
	id := itoa(o.ids)
	crop := ""
	for i, side := range []string{"t", "b", "l", "r"} {
		if v := int(int32(sh.props[0x100+i])); v != 0 {
			crop += fmt.Sprintf(` %s="%d"`, side, v*100000>>16)
		}
	}
	return g.anchor(sh.place) + `<xdr:pic><xdr:nvPicPr><xdr:cNvPr id="` + id + `" name="Picture ` + id + `"/>` +
		`<xdr:cNvPicPr/></xdr:nvPicPr><xdr:blipFill><a:blip r:embed="` + o.rel("image", "../media/"+name) +
		`"/><a:srcRect` + crop + `/><a:stretch><a:fillRect/></a:stretch></xdr:blipFill>` +
		`<xdr:spPr>` + sh.turned() + `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></xdr:spPr></xdr:pic><xdr:clientData/></xdr:twoCellAnchor>`
}

var dashes = [11]string{"", "sysDash", "sysDot", "sysDashDot", "sysDashDotDot", "dot", "dash", "lgDash", "dashDot", "lgDashDot", "lgDashDotDot"}

// drawn writes one shape or text box of a sheet.
func (b *book) drawn(g grid, sh shape, o object) string {
	switch o.kind {
	case 5, 7, 11, 12, 13, 14, 16, 17, 18, 19, 20, 25: // charts and the parts of forms, notes
		return ""
	}
	preset, ok := odraw.Presets[sh.kind]
	if !ok {
		preset = "rect"
		if sh.kind == 0 && sh.path == nil {
			return ""
		}
	}
	flag := func(id, bit int) bool { // set unless the file says not
		v, ok := sh.props[id]
		return !ok || v&(bit<<16) == 0 || v&bit != 0
	}
	fill, line, shade := "none", "none", ""
	if isLine := preset == "line" || strings.HasSuffix(preset, "Connector1"); flag(0x1BF, 0x10) && !isLine {
		fill = "FFFFFF"
		if v, ok := sh.props[0x181]; ok {
			fill = b.artColour(v)
		}
		shade = b.gradient(sh.props, fill)
	}
	if flag(0x1FF, 8) {
		line = "000000"
		if v, ok := sh.props[0x1C0]; ok {
			line = b.artColour(v)
		}
	}
	width := 9525
	if v := sh.props[0x1CB]; v > 0 {
		width = v
	}
	dash := ""
	if v := sh.props[0x1CE]; v > 0 {
		dash = `<a:prstDash val="` + dashes[min(v, 10)] + `"/>`
	}
	b.out.ids++
	id := itoa(b.out.ids)
	outline := `<a:prstGeom prst="` + preset + `"><a:avLst/></a:prstGeom>`
	if sh.path != nil {
		b.spend(len(sh.path.Steps))
		outline = sh.path.XML(fill != "none")
	}
	return g.anchor(sh.place) + `<xdr:sp macro="" textlink=""><xdr:nvSpPr><xdr:cNvPr id="` + id + `" name="Shape ` + id + `"/><xdr:cNvSpPr/></xdr:nvSpPr><xdr:spPr>` +
		sh.turned() + outline + cmp.Or(shade, paint(fill)) +
		`<a:ln w="` + itoa(width) + `">` + paint(line) + dash + `</a:ln></xdr:spPr>` + b.words(o) + `</xdr:sp><xdr:clientData/></xdr:twoCellAnchor>`
}

// gradient gives a fill that shades along a line into the back colour, "" for
// a fill of another kind.
// shortcut: two colours; shades from a middle or along the outline go along a
// line too.
func (b *book) gradient(props map[int]int, fill string) string {
	if kind := props[0x180]; kind < 4 || kind > 7 {
		return ""
	}
	back := "FFFFFF"
	if v, ok := props[0x183]; ok {
		back = b.artColour(v)
	}
	// The angle is 16.16, and 0 shades from the top down; the focus is where
	// the fill colour stands, in percent of the way.
	angle := (90 + int(int32(props[0x18B]))/65536) % 360
	focus := int(int32(props[0x18C]))
	first, last := back, fill
	if focus == 100 || focus == -100 {
		first, last = last, first
	}
	stop := func(at int, colour string) string {
		return `<a:gs pos="` + itoa(at*1000) + `"><a:srgbClr val="` + colour + `"/></a:gs>`
	}
	stops := stop(0, first) + stop(100, last)
	if focus > -100 && focus < 100 && focus != 0 {
		outer, inner := fill, back
		if focus < 0 {
			outer, inner = back, fill
		}
		stops = stop(0, outer) + stop(100-max(focus, -focus), inner) + stop(100, outer)
	}
	return `<a:gradFill rotWithShape="1"><a:gsLst>` + stops + `</a:gsLst><a:lin ang="` + itoa((angle+360)%360*60000) + `" scaled="1"/></a:gradFill>`
}

// words writes the text of a shape in its fonts.
func (b *book) words(o object) string {
	if len(o.text) == 0 {
		return ""
	}
	align := [8]string{"l", "l", "ctr", "r", "just", "l", "l", "l"}[o.align>>1&7]
	start := `<a:p><a:pPr algn="` + align + `"/>`
	var w strings.Builder
	w.WriteString(`<xdr:txBody><a:bodyPr vertOverflow="clip" horzOverflow="clip" lIns="27432" tIns="22860" rIns="27432" bIns="22860" anchor="` +
		[8]string{"t", "t", "ctr", "b", "t", "t", "t", "t"}[o.align>>4&7] + `"/><a:lstStyle/>` + start)
	runs := o.runs
	if len(runs) == 0 || runs[0].at > 0 {
		runs = append([]run{{0, 0}}, runs...)
	}
	for i, r := range runs {
		to := len(o.text)
		if i+1 < len(runs) {
			to = min(runs[i+1].at, to)
		}
		if r.at >= to {
			continue
		}
		look := `<a:rPr lang="vi-VN" sz="1000"/>`
		if r.font < len(b.fonts) {
			look = b.artFont(b.fonts[r.font])
		}
		for n, part := range strings.Split(string(utf16.Decode(o.text[r.at:to])), "\n") {
			if n > 0 {
				w.WriteString("</a:p>" + start)
			}
			if part != "" {
				w.WriteString("<a:r>" + look + "<a:t>" + escape(part) + "</a:t></a:r>")
			}
		}
	}
	return w.String() + "</a:p></xdr:txBody>"
}

// artFont writes a font of the workbook the way drawings name one.
func (b *book) artFont(f font) string {
	out := `<a:rPr lang="vi-VN" sz="` + itoa(max(f.height*5, 100)) + `"`
	if f.options&1 != 0 || f.weight >= 700 {
		out += ` b="1"`
	}
	if f.options&2 != 0 {
		out += ` i="1"`
	}
	if f.underline != 0 {
		out += ` u="sng"`
	}
	out += ">"
	if c := b.colour(f.colour); c != "" {
		out += paint(c[2:])
	}
	return out + `<a:latin typeface="` + escape(f.name) + `"/></a:rPr>`
}

// artColour gives the colour of a property: of the palette, or red, green, blue.
func (b *book) artColour(value int) string {
	if value>>24&8 != 0 {
		if c := b.colour(value & 0xFFFF); c != "" {
			return c[2:]
		}
		return "FFFFFF"
	}
	return rgbOf(value)
}

// rgbOf gives a colour of the file, which keeps blue last.
func rgbOf(value int) string {
	return fmt.Sprintf("%02X%02X%02X", value&0xFF, value>>8&0xFF, value>>16&0xFF)
}
